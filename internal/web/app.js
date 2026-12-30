'use strict'

const element = id => document.getElementById(id)
const text = value => String(value ?? '').replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('"', '&quot;').replaceAll("'", '&#39;')
const list = value => Array.isArray(value) ? value.map(text).join('<br>') : text(value)
const time = seconds => {
  const ms = Math.round(seconds * 1000)
  return [Math.floor(ms / 3600000), Math.floor(ms / 60000) % 60, Math.floor(ms / 1000) % 60].map(x => String(x).padStart(2, '0')).join(':') + '.' + String(ms % 1000).padStart(3, '0')
}
const table = (labels, rows) => '<table class="dataTable"><thead><tr>' + labels.map(x => '<th scope="col">' + text(x) + '</th>').join('') + '</tr></thead><tbody>' + rows.map(row => '<tr>' + row.map((x, i) => '<td data-label="' + text(labels[i]) + '">' + (labels[i] === 'Result' ? comparisonResult(x) : list(x)) + '</td>').join('') + '</tr>').join('') + '</tbody></table>'

let token = ''
async function request(path, body) {
  if (!token) {
    const dialog = element('auth')
    dialog.returnValue = ''
    dialog.showModal()
    await new Promise(resolve => dialog.addEventListener('close', resolve, {once:true}))
    const input = dialog.querySelector('input')
    if (dialog.returnValue === 'continue') token = input.value
    input.value = ''
    if (!token) throw new Error('No changes made.')
  }
  const response = await fetch('/api/v1/' + path, {
    method:'POST', headers:{'Content-Type':'application/json', 'Authorization':'Bearer ' + token, 'Abp-Actor':'web'},
    body:JSON.stringify(body)
  })
  if (response.status === 401) token = ''
  const data = await response.json()
  if (!response.ok) throw new Error(data.Message || 'The request failed.')
  return data
}

function openTree(value, key = '', depth = 0) {
  const label = key === '' ? '' : '<span class="jkey">' + text(key) + '</span><span class="colon">: </span>'
  if (value === null || typeof value !== 'object') {
    return '<div class="leaf">' + label + '<span class="j' + (value === null ? 'null' : typeof value) + '">' + text(JSON.stringify(value)) + '</span></div>'
  }
  const entries = Object.entries(value)
  const array = Array.isArray(value)
  const summary = label + '<span class="jtype">' + (array ? '[ ]' : '{ }') + '</span><span class="jcount">' + entries.length + (array ? ' items' : ' fields') + '</span>'
  if (!entries.length) return '<div class="leaf">' + summary + '</div>'
  return '<details ' + (depth === 0 || key === 'stages' ? 'open' : '') + '><summary>' + summary + '</summary><div class="branch">' + entries.map(([k, v]) => openTree(v, k, depth + 1)).join('') + '</div></details>'
}

function documentView(target, name, data, summary) {
  target.innerHTML = '<div class="jsonScreen"><a class="link back" href="?tab=files">Back to saved files</a><div class="jsonHead"><div class="sourceRef"><strong>' + text(name) + '</strong><span>Version ' + text(data.version) + '</span></div><div class="viewMode"><button>Table</button><button>Tree</button><button>Raw JSON</button></div></div><div class="tablePanel">' + summary + '</div><div class="jsonPanel" hidden><div class="jsonTools"><div class="expandTools"><button class="link">Expand all</button><button class="link">Collapse all</button></div><button class="link" id="copyJSON">Copy JSON</button></div><div class="jsonTree"></div><pre class="jsonRaw" hidden></pre></div></div>'
  const views = target.querySelectorAll('.viewMode button')
  const tree = target.querySelector('.jsonTree')
  const raw = target.querySelector('.jsonRaw')
  const tools = target.querySelector('.expandTools')
  const format = mode => {
    views.forEach((v, i) => v.setAttribute('aria-pressed', String(mode === i)))
    target.querySelector('.tablePanel').hidden = mode !== 0
    target.querySelector('.jsonPanel').hidden = mode === 0
    tree.hidden = tools.hidden = mode !== 1
    raw.hidden = mode !== 2
    if (mode === 1 && !tree.hasChildNodes()) tree.innerHTML = openTree(data)
    if (mode === 2) raw.textContent = JSON.stringify(data, null, 2)
  }
  views.forEach((button, i) => button.onclick = () => format(i))
  tools.querySelectorAll('button').forEach((button, i) => button.onclick = () => tree.querySelectorAll('details').forEach((node, j) => node.open = !i || !j))
  element('copyJSON').onclick = async () => {
    try {
      await navigator.clipboard.writeText(JSON.stringify(data, null, 2))
      element('copyJSON').textContent = 'Copied'
    } catch {
      format(2)
      const range = document.createRange()
      range.selectNodeContents(raw)
      const selection = window.getSelection()
      selection.removeAllRanges()
      selection.addRange(range)
      element('copyJSON').textContent = 'Text selected'
    }
  }
  format(0)
}

function start() {
  const source = element('data')
  if (!source) return
  const {Detail: detail, Files: files, Phases: phases, Question: question, Selected: selected} = JSON.parse(source.textContent)
  const book = detail.Book
  const record = files.Record
  const params = new URLSearchParams(location.search)
  const run = files.Run ? '&run=' + encodeURIComponent(files.Run) : ''
  const phase = record.stages?.[selected]
  const cover = index => '/books/' + encodeURIComponent(book.ID) + '/covers/' + index + '?run=' + encodeURIComponent(files.Run)
  const covers = () => '<div class="coverstrip">' + (record.covers || []).map((name, i) => '<a href="' + cover(i) + '"><img class="cover" src="' + cover(i) + '" alt="' + text(name) + '"><small>' + (i + 1) + '</small></a>').join('') + '</div>'
  const effects = diffs => table(['Server','Field','Library value','Server value'], (diffs || []).map(d => [d.source === 'abs' ? 'Audiobookshelf' : d.source === 'plex' ? 'Plex' : d.source, d.field.replaceAll('_',' '), d.expected, d.actual]))
  const phaseSummary = key => {
    const info = record.stages?.[key]
    if (!info) return ''
    const result = info.result || {}
    if (key === 'gather') {
      const editions = result.editions || []
      return covers() + table(['Store','Edition','Length','Cover'], editions.map(e => [e.store.toUpperCase(), e.asin, e.minutes ? e.minutes + ' min' : '—', e.cover ? e.cover.width + ' px' : '—']))
    }
    if (key === 'publish' && result.differences?.length) return effects(result.differences)
    if (key === 'chapters') {
      const marks = result.list || []
      const proposals = info.input?.edition_marks?.list || info.input?.file_marks?.list || []
      const rows = marks.map((m,i) => [i+1, m.title, proposals[i] ? time(proposals[i].start) : '—', time(m.start)])
      for (let i = marks.length; i < proposals.length; i++) rows.push([i+1, proposals[i].title,time(proposals[i].start),'Removed'])
      return table(['Mark','Title','Proposed','Final'], rows)
    }
    if (key === 'intake') return table(['Track','File','Codec','Length'], (result.files || []).map(f => [f.track,f.path,f.codec,time(f.duration)]))
    if (key === 'transform' && result.file) return table(['Setting','Value'], [['Encoding',result.encoder || result.codec],['Bitrate',result.bitrate_k + ' kbit/s'],['Channels',result.channels],['Duration',time(result.duration)]])
    if (key === 'match' && result.title) return table(['Field','Proposal'], [['Title',result.title],['Edition',result.audible?.asin],['Credits',(result.credits || []).map(c => c.name)]])
    return ''
  }
  if (element('stageData')) {
    element('stageData').innerHTML = phaseSummary(selected)
    const number = phases.find(p => p.Key === selected)?.Number * 10
    element('stageEvents').innerHTML = (detail.Events || []).filter(e => e.Stage === number).map(e => '<div class="event"><time>' + text(new Date(e.At).toLocaleTimeString('en-GB')) + '</time><span>' + text(e.Message || e.Kind) + '</span></div>').join('')
    if (!phase && selected === 'gather') element('stageData').innerHTML = covers()
  }
  if (element('files')) {
    const target = element('files')
    const requested = params.get('file')
    const documents = [
      ['pipeline','pipeline.json',record,files.Run ? 'Run history · saved after Publish' : 'Pipeline · working folder'],
      ['heard','gathered/heard.json',files.Heard,'Speech recognition · Chapters'],
      ['library','audiobook.json',files.Library,'Final metadata · library folder']
    ].filter(([, , data]) => data?.version)
    const document = documents.find(([key]) => requested === key)
    if (document) {
      const [key,name,data] = document
      const choice = params.get('phase')
      let summary = ''
      if (key === 'pipeline') {
        if (choice && record.stages[choice]) {
          summary = '<div class="foot"><a class="link" href="?tab=files&file=pipeline' + run + '">All phases</a><code>stages.' + text(choice) + '</code></div><p>' + text(record.stages[choice].summary) + '</p>' + phaseSummary(choice)
        } else {
          summary = '<table class="dataTable stages"><thead><tr><th>Phase</th><th>Time</th><th>Result</th><th>Decision or check</th></tr></thead><tbody>' + phases.filter(p => record.stages[p.Key]).map(p => {
            const stage = record.stages[p.Key]
            return '<tr><td><a class="stageName" href="?tab=files&file=pipeline&phase=' + p.Key + run + '">' + text(p.Name) + '</a></td><td>' + text(p.Time) + '</td><td>' + text(stage.summary) + '</td><td>' + text(stage.decision || stage.status) + '</td></tr>'
          }).join('') + '</tbody></table>'
        }
      } else if (key === 'heard') {
        summary = table(['Start','Window','Recognised speech'],Object.entries(data.Pieces || {}).sort((a,b) => parseFloat(a[0])-parseFloat(b[0])).map(([k,v]) => [time(parseFloat(k)),k.split('/')[1]+'s',v||'No speech detected']))
      } else {
        const d = data.details
        summary = table(['Field','Library value'],[['Title',d.title],['Subtitle',d.subtitle],['Credits',d.credits?.map(c => c.name + ' · ' + c.role)],['Publisher',d.publisher],['Year',d.original_year],['Audio',data.audio.file],['Duration',time(data.audio.duration)],['Chapters',data.final_chapters.list?.length],['Cover',d.cover?.file]])
      }
      documentView(target,name,data,summary)
    } else {
      const saved = (files.Runs || []).find(r => r.ID === files.Run)
      const date = value => new Date(value).toLocaleDateString('en-GB',{day:'numeric',month:'short',year:'numeric'})
      const options = (files.Runs || []).map(r => '<a class="link" href="?tab=files&run=' + encodeURIComponent(r.ID) + '">' + text(new Date(r.Saved).toLocaleString('en-GB')) + '</a>').join(' · ')
      target.innerHTML = '<div class="panel"><div class="paneltop"><h2>Saved files</h2>' + (saved ? '<div class="saving"><span>' + (saved.Keep ? 'Kept indefinitely' : 'Expires ' + date(saved.Expires)) + '</span><button class="btn primary" id="keep">' + (saved.Keep ? 'Restore expiry' : 'Keep this run') + '</button></div>' : '') + '</div><div class="columns"><div><h3>Cover images</h3>' + (record.covers?.length ? covers() : '<p>No saved covers.</p>') + '</div><div><h3>Documents</h3>' + documents.map(([key,name,data,origin]) => '<a class="artifact" href="?tab=files&file=' + key + run + '"><span class="sourceRef"><strong>' + text(name) + '</strong><span>Version ' + text(data.version) + ' · ' + origin + '</span></span><span class="link">View table</span></a>').join('') + '</div></div></div><p id="feedback" class="feedback" role="status"></p>' + (options ? '<div class="foot">' + options + '</div>' : '') + '<p class="info">The library book and log stay after temporary files expire.</p>'
      if (saved) element('keep').onclick = async () => {
        try {
          await request('history/keep',{ID:book.ID,Run:files.Run,Keep:!saved.Keep})
          location.reload()
        } catch (e) { element('feedback').textContent = e.message }
      }
    }
  }
  if (element('review')) renderReview(detail,question,record.covers || [])
}

function descriptionComparison(file,proposal) {
  if (!file && !proposal) return ''
  const result = !proposal ? 'Remove' : !file ? 'Add' : file === proposal ? 'Unchanged' : 'Replace'
  const first = file.split(' ')
  const second = proposal.split(' ')
  let start = 0, end = 0
  while (start < first.length && first[start] === second[start]) start++
  while (end < Math.min(first.length,second.length) - start && first.at(-1-end) === second.at(-1-end)) end++
  const highlight = words => {
    if (result !== 'Replace' || start + end < Math.max(first.length,second.length)/2) return text(words.join(' '))
    const parts = [text(words.slice(0,start).join(' '))]
    const changed = words.slice(start, words.length-end)
    if (changed.length) parts.push('<mark>' + text(changed.join(' ')) + '</mark>')
    parts.push(text(words.slice(words.length-end).join(' ')))
    return parts.filter(Boolean).join(' ')
  }
  return '<h3>Description · ' + result + '</h3><div class="descriptions"><p><b>Files</b>' + (highlight(first) || '—') + '</p><p><b>Proposal</b>' + (highlight(second) || '—') + '</p></div>'
}

function editionComparison(candidate, book, source, artwork) {
  const {edition, evidence, number, proposal} = candidate
  const e = proposal || edition
  const cover = '/books/' + encodeURIComponent(book.ID) + '/edition/' + number + '/cover'
  const rows = [...evidence].sort((a,b) => Number(a.result === 'Agrees') - Number(b.result === 'Agrees'))
  const changes = []
  if (proposal) {
    for (const field of ['title','subtitle','publisher','language','release_date','abridged','description']) {
      if (proposal[field] !== edition[field]) changes.push([field.replaceAll('_',' '),proposal[field] || 'Cleared'])
    }
    for (const role of ['author','narrator']) {
      const names = data => (data.credits || []).filter(c => c.role === role).map(c => c.name).join('; ')
      if (names(proposal) !== names(edition)) changes.push([role,names(proposal) || 'Cleared'])
    }
  }
  const comparison = table(['Field','Files','Edition','Result'], rows.map(row => [row.field,row.files || 'Unknown',row.edition || 'Unknown',row]))
  const edits = changes.length ? '<h3>Changes to the edition</h3>' + table(['Field','Proposal'],changes) : ''
  const explanation = candidate.points < 0 ? '<p class="scoreGuide">Title and length both differ, so abp excluded this edition from automatic selection.</p>' : '<p class="scoreGuide">Match score: ' + candidate.points + ' of ' + candidate.max_points + ' points. Missing information earns no points.</p>'
  const tags = source.files?.filter(f => !f.ignored).map(f => f.tags || {}) || []
  const original = (...keys) => [...new Set(tags.map(t => keys.map(k => t[k]).find(Boolean)).filter(Boolean))].join(' · ')
  const extra = [
    ['Publisher',original('publisher'),e.publisher],
    ['Release date',original('date','year'),e.release_date],
    ['Subtitle',original('subtitle'),e.subtitle],
    ['Original year',original('originaldate'),e.original_year || ''],
    ['Sort title',original('album-sort','sort_album','sort_title'),e.sort_title],
    ['Series',original('series'),e.series?.map(s => s.name + ' ' + s.position).join(' · ')],
    ['Genres',original('genre'),e.genres?.join(' · ')],
    ['Audible ID',source.tags.asin,edition.asin],
    ['Store',source.tags.store,edition.store],
    ['Translator',original('translator'),e.credits?.filter(c => c.role === 'translator').map(c => c.name).join(' · ')]
  ].filter(([,file,other]) => file || other)
  const rowsExtra = extra.map(([label,file,other]) => [label,file || '—',other || '—',!other ? 'Remove' : !file ? 'Add' : file === other ? 'Unchanged' : 'Replace'])
  const metadata = '<h3>Other metadata</h3>' + table(['Field','Files','Proposal','After approval'],rowsExtra)
  const fileDescription = original('description','synopsis','comment')
  const description = e.description || ''
  const descriptions = descriptionComparison(fileDescription,description)
  const images = artwork.filter(a => a.value.startsWith('file:') || a.value === 'edition:' + number || a.cover.file === e.cover?.file)
  const image = images.map(a => '<a data-cover href="' + a.url + '"><img class="cover" src="' + a.url + '" alt=""><span>' + text(a.label) + ' · ' + a.cover.width + ' × ' + a.cover.height + (a.cover.file === e.cover?.file ? ' · Proposed' : '') + '</span></a>').join('')
  const covers = '<div class="artwork">' + image + '</div>' + (e.cover ? '<a data-cover href="' + cover + '" class="link">' + icon('image') + ' View cover</a>' : '<p>Add a cover to continue.</p>')
  const marks = edition.chapters.list || []
  const embedded = []
  let offset = 0
  for (const file of source.files || []) {
    if (file.ignored) continue
    for (const mark of file.chapters || []) embedded.push({...mark,start:mark.start + offset})
    offset += file.duration
  }
  const markText = mark => mark ? time(mark.start) + ' · ' + mark.title : '—'
  const pairs = Array.from({length:Math.max(embedded.length,marks.length)},(_,i) => [i+1,markText(embedded[i]),markText(marks[i])])
  const details = '<h3>Chapters</h3><p>' + embedded.length + ' embedded marks · ' + marks.length + ' Audible marks</p>' +
    (pairs.length ? '<details><summary class="link">Compare chapter marks</summary>' + table(['#','Files','Audible'],pairs) + '</details>' : '')
  return {
    summary: '<div class="comparisonHead"><h3>' + text(e.title) + '</h3></div>' + covers + edits + comparison + explanation + metadata + descriptions,
    details
  }
}

function storeFlag(store) {
  const country = (store === 'uk' ? 'gb' : store).toUpperCase()
  if (!/^[A-Z]{2}$/.test(country)) return ''
  return '<span class="storeFlag" aria-hidden="true">' + [...country].map(c => String.fromCodePoint(0x1f1e6 + c.charCodeAt(0) - 65)).join('') + '</span>'
}

function showEditions(q, book, submit, formFor, doc, artwork) {
  const candidates = q.editions
  const picker = element('editionPicker')
  const primary = element('acceptEdition')
  const proposed = candidates.find(c => c.selected)
  const cards = candidates.map(candidate => {
    const {edition:e,number,points,max_points,selected} = candidate
    const card = document.createElement('label')
    card.className = 'editionCard'
    const cover = (candidate.proposal || e).cover ? '<img class="cover" alt="" src="/books/' + encodeURIComponent(book.ID) + '/edition/' + number + '/cover">' : ''
    const label = points < 0 ? 'Title and length differ' : points + '/' + max_points + ' points'
    const tone = points === max_points ? 'green' : points < 0 || candidate.evidence.some(row => row.result === 'Differs') ? 'warn' : 'blue'
    card.innerHTML = '<input type="radio" name="edition">' + cover + '<span class="editionBody"><span class="editionHead"><strong>' + storeFlag(e.store) + ' Audible ' + text(e.store.toUpperCase()) + '</strong><span class="' + tone + '">' + text(label) + '</span></span>' +
      '<b>' + text(e.publisher || e.title) + '</b><small>' + text(e.asin) + (e.companion_pdf ? ' · Companion PDF' : '') + '</small>' +
      (selected || candidate.summary === 'Publisher ' + e.publisher ? '' : '<small>' + text(candidate.summary.replace('Publisher ' + e.publisher + ' · ','')) + '</small>') +
      '<span class="selection"></span></span>'
    card.querySelector('input').onchange = () => select(candidate)
    picker.append(card)
    return card
  })
  function select(candidate) {
    const {edition:e} = candidate
    cards.forEach((card,i) => {
      const current = candidates[i] === candidate
      card.querySelector('input').checked = current
      card.querySelector('.selection').textContent = current ? 'Selected' : candidates[i].selected ? 'Proposed' : 'Preview'
    })
    const view = editionComparison(candidate,book,doc.source,artwork)
    element('comparison').innerHTML = view.summary + '<p id="candidateIssues" class="warn"></p>'
    const details = element('editionDetails')
    const expanded = details.querySelector('details')?.open
    details.innerHTML = view.details
    if (expanded && details.querySelector('details')) details.querySelector('details').open = true
    const store = e.store.toUpperCase()
    const issue = candidate.proposal?.doubts?.filter(d => !d.startsWith('these fit equally well:') && !d.startsWith('found only by search')) || []
    element('candidateIssues').textContent = issue.join(' · ')
    const accept = element('acceptChoice')
    accept.querySelector('strong').textContent = 'Accept ' + store + ' edition'
    const radio = accept.querySelector('input')
    const missing = !(candidate.proposal || e).cover
    accept.querySelector('span').textContent = missing ? 'Review the edition and pick artwork before continuing.' : 'Use these details and cover, then check the chapter marks against your audio.'
    if (missing) accept.querySelector('strong').textContent = 'Choose ' + store + ' edition'
    radio.onchange = () => choose(missing ? 'Choose edition and add a cover' : 'Accept and check chapters', () => submit({Action:missing ? 'edition' : 'yes',Value:e.asin + ':' + e.store}))
    radio.checked = true
    radio.onchange()
  }
  const actions = element('matchActions')
  function choose(label,run) {
    primary.textContent = label
    primary.onclick = run
  }
  const actionIcons = {yes:'circle-check', set:'pencil-line', edition:'link', none:'file-music', skip:'bookmark',generate:'image',artwork:'image'}
  const options = [
    ['yes','Accept edition','Use these details and cover, then check the chapter marks against your audio.','Accept and check chapters'],
    ['set','Edit details','Change a field or replace the cover, then review the result.','Choose a field'],
    ['artwork','Choose artwork','Use an image from the files or another edition, then review the result.','Choose artwork'],
    ['generate','Generate a cover','Preview the title and author on a square cover. Choose a color before saving.','Preview cover'],
    ['edition','Enter an Audible link or ID','Look up a different edition and review its details.','Enter link or ID'],
    ['none','Use file details','Leave Audible out and fill in any missing fields by hand.','Use file details'],
    ['skip','Leave for later','Keep the book in Review and return to the queue.','Return to Review']
  ]
  for (const [name,label,hint,next] of options) {
    const choice = q.choices.find(c => c.action === name)
    if (!choice) continue
    const card = document.createElement('label')
    card.className = 'actionCard'
    if (name==='yes') card.id='acceptChoice'
    card.innerHTML = '<input type="radio" name="matchAction">' + icon(actionIcons[name]) + '<strong>' + text(label) + '</strong><span>' + text(hint) + '</span>'
    card.querySelector('input').onchange = () => choose(next,() => {
      if (name==='skip') location.assign('/review')
      else if (name==='none') submit({Action:name})
      else formFor(choice)
    })
    actions.append(card)
  }
  select(proposed || candidates[0])
}

function renderReview(detail, q, covers) {
  const panel = element('review')
  const book = detail.Book
  const doc = detail.Document
  const artwork = (q.artwork || []).map(a => ({...a,url:'/books/' + encodeURIComponent(book.ID) + '/covers/' + covers.indexOf(a.cover.file.split('/').pop())})).filter(a => !a.url.endsWith('/-1'))
  const choices = q.choices || []
  const marks = q.marks || []
  const notes = (q.notes || []).map(line => '<p>' + text(line) + '</p>').join('')
  const editions = q.editions?.length ? '<p class="selectionReason">' + text(q.selection) + '</p><div class="editionReview ' + (q.editions.length > 3 ? 'many' : '') + '"><div id="editionPicker" class="editions" role="group" aria-label="Audible editions"></div><div class="editionPreview"><section id="comparison" aria-live="polite"></section><section id="editionDetails"></section></div></div>' : ''
  const marksTable = rows => '<table class="dataTable"><thead><tr><th>Mark</th><th>Start</th><th>Duration</th><th>Title</th></tr></thead><tbody>' + rows.map(mark => '<tr><td data-label="Mark">' + mark.number + '</td><td data-label="Start">' + text(mark.time) + '</td><td data-label="Duration">' + text(mark.duration) + '</td><td data-label="Title">' + text(mark.title) + (mark.doubt ? '<div class="chapterNote">' + text(mark.doubt) + '</div>' : '') + (choices.some(c => c.action === 'play') ? '<button class="link play" data-mark="' + mark.number + '">Listen around mark</button>' : '') + '</td></tr>').join('') + '</tbody></table>'
  const flagged = marks.filter(m => m.doubt)
  const other = marks.filter(m => !m.doubt)
  let chapters = flagged.length ? '<h3>Check ' + (flagged.length === 1 ? 'this chapter' : 'these chapters') + '</h3>' + marksTable(flagged) : ''
  if (other.length) chapters += '<details class="full" ' + (q.all || !flagged.length ? 'open' : '') + '><summary class="link">' + (flagged.length ? 'Other chapters' : 'All chapters') + '</summary>' + marksTable(other) + '</details>'
  panel.innerHTML = '<div id="reasons">' + notes + '</div>' + editions + '<div id="audio"></div>' + chapters + '<div class="actions" id="choices"></div><div id="action"></div><p class="feedback" id="feedback" role="status"></p>'
  const feedback = element('feedback')
  const action = element('action')
  const current = {ID:book.ID, UpdatedAt:book.UpdatedAt}
  const submit = async (answer, preview = false) => {
    feedback.textContent = ''
    try {
      const result = await request('review', {...current, Answer:answer, Preview:preview})
      if (preview) {
        action.innerHTML = '<h3>Apply these chapter changes?</h3><pre>' + text([...(result.removed||[]).map(x=>'− '+x),...(result.added||[]).map(x=>'+ '+x)].join('\n')) + '</pre><div class="actions"><button class="btn primary" id="apply">Apply and continue</button><button class="btn" id="discard">Discard changes</button></div>'
        element('apply').onclick = () => submit(answer)
        element('discard').onclick = () => {action.replaceChildren()}
      } else {
        location.assign('/books/' + encodeURIComponent(book.ID))
      }
    } catch (e) {feedback.textContent = e.message}
  }

  panel.querySelectorAll('.play').forEach(button => button.onclick = async () => {
    const target = element('audio')
    const mark = Number(button.dataset.mark)
    target.textContent = 'Fetching audio…'
    try {
      const encoded = await request('clip',{ID:book.ID,Mark:mark})
      const bytes = Uint8Array.from(atob(encoded),ch => ch.charCodeAt(0))
      const audio = document.createElement('audio')
      audio.controls = true
      audio.src = URL.createObjectURL(new Blob([bytes],{type:'audio/wav'}))
      const position = document.createElement('p')
      const start = doc.final_chapters.list[mark-1].start
      const offset = Math.min(3,start)
      audio.ontimeupdate = () => {position.textContent = time(start-offset+audio.currentTime) + ' · Mark ' + time(start)}
      target.replaceChildren(position,audio)
      target.scrollIntoView({block:'nearest'})
      await audio.play()
    } catch (e) {target.textContent = e.message}
  })
  const formFor = choice => {
    const name = choice.action
    if (name === 'artwork') {
      action.innerHTML = '<div class="artwork">' + artwork.map(a => '<button class="btn"><img class="cover" src="' + a.url + '" alt="">Use ' + text(a.label) + '</button>').join('') + '</div>'
      action.querySelectorAll('button').forEach((button,i) => {button.onclick = () => submit({Action:name,Value:artwork[i].value})})
      action.scrollIntoView({block:'nearest'})
      return
    }
    if (name === 'generate') {
      action.innerHTML = '<div class="actionForm"><label>Color<select><option value="">Default</option>' + q.colors.map((color,i) => '<option value="' + (i+1) + '">' + text(color) + '</option>').join('') + '</select></label><img width="260" alt="Generated cover preview" hidden><button class="btn primary" disabled>Use this cover and review again</button><button class="btn">Go back</button></div>'
      const select = action.querySelector('select')
      const image = action.querySelector('img')
      const save = action.querySelector('button')
      const preview = async () => {
        const answer = {Action:name,Value:select.value}
        save.disabled = true
        image.hidden = true
        feedback.textContent = 'Generating cover…'
        try {
          const data = await request('review',{...current,Answer:answer,Preview:true})
          if (!image.isConnected || select.value !== answer.Value) return
          image.src = 'data:image/png;base64,' + data
          image.hidden = false
          save.disabled = false
          save.onclick = () => submit(answer)
          feedback.textContent = ''
        } catch (e) {feedback.textContent = e.message}
      }
      select.onchange = preview
      action.querySelector('button:last-child').onclick = () => {action.replaceChildren(); feedback.textContent = ''}
      preview()
      action.scrollIntoView({block:'nearest'})
      return
    }
    if (['yes','retry','none','replace','keep'].includes(name)) {
      action.innerHTML = '<div class="actions"><button class="btn primary" id="confirm">' + text(choice.label) + '</button><button class="btn" id="cancel">Go back</button></div>'
      element('confirm').onclick = () => submit({Action:name})
      element('cancel').onclick = () => action.replaceChildren()
      return
    }
    const form = document.createElement('form')
    form.className = 'actionForm'
    const fields = q.fields || []
    const edit = name === 'edit' || name === 'order'
    const chapter = name === 'move' || name === 'rename'
    const label = name === 'edition' ? 'Audible link or ID' : name === 'move' ? 'New start time' : name === 'rename' ? 'New chapter title' : 'Value'
    form.innerHTML = (name === 'set' ? '<label>Field<select name="field">' + fields.map(f => '<option>' + text(f) + '</option>').join('') + '</select></label>' : '') +
      (chapter ? '<label>Chapter<select name="mark">' + marks.map(m => '<option value="' + m.number + '">' + m.number + ' · ' + text(m.title) + '</option>').join('') + '</select></label>' : '') +
      '<label>' + text(label) + (edit ? '<textarea name="value" required></textarea>' : '<input name="value" required>') + '</label><button class="btn primary" type="submit">' + (chapter || name === 'edit' ? 'Preview changes' : 'Save and continue') + '</button><button class="btn" type="button">Go back</button>'
    const input = form.elements.value
    if (name === 'edit') input.value = [...marks].sort((a,b)=>a.number-b.number).map(m => m.time + ' ' + m.title).join('\n')
    if (name === 'order') input.value = (doc.source.files || []).map(f => f.path).join('\n')
    if (name === 'set') {
      const changeField = () => {
        input.type = form.elements.field.value === 'cover' ? 'file' : 'text'
        input.accept = 'image/jpeg,image/png'
      }
      form.elements.field.onchange = changeField
      changeField()
    }
    form.querySelector('button[type=button]').onclick = () => action.replaceChildren()
    form.onsubmit = async event => {
      event.preventDefault()
      const answer = {Action:name,Field:form.elements.field?.value,Mark:Number(form.elements.mark?.value || 0),Value:input.value}
      if (input.type === 'file') {
        const file = input.files[0]
        if (file.size > 20*1024*1024) {feedback.textContent='Cover exceeds 20 MB.'; return}
        const bytes = new Uint8Array(await file.arrayBuffer())
        let content = ''
        for (let i=0;i<bytes.length;i+=8192) content += String.fromCharCode(...bytes.slice(i,i+8192))
        answer.Cover = btoa(content)
      }
      await submit(answer, chapter || name === 'edit')
    }
    action.replaceChildren(form)
    form.scrollIntoView({block:'nearest'})
  }
  const toolbar = element('choices')
  if (editions) {
    toolbar.insertAdjacentHTML('beforebegin','<section class="matchDecision"><h2 id="decisionTitle">What should abp do next?</h2><div id="matchActions" role="group" aria-labelledby="decisionTitle"></div></section>')
    toolbar.innerHTML = '<button type="button" class="btn primary" id="acceptEdition"></button>'
    showEditions(q,book,submit,formFor,doc,artwork)
    return
  }
  const mainAction = choices.find(c => c.action === 'yes') || choices[0]
  let extra
  for (const choice of choices) {
    if (choice.action === 'play') continue
    const to = {skip:'/review', all:'?tab=review&all=true', differences:'?tab=review',cover:'/books/'+encodeURIComponent(book.ID)+'/cover'}[choice.action]
    const button = document.createElement(to ? 'a' : 'button')
    const primary = choice === mainAction
    const secondary = ['all','differences','edit'].includes(choice.action)
    button.className = primary ? 'btn primary' : secondary ? 'link' : ''
    button.textContent = choice.label
    if (to) {
      button.href = to
      if (choice.action === 'cover') button.dataset.cover = ''
    } else button.onclick = () => formFor(choice)
    if (primary || secondary) toolbar.append(button)
    else {
      if (!extra) extra = actionList(toolbar)
      const item = document.createElement('div')
      button.className = 'link'
      item.append(button)
      extra.append(item)
    }
  }
}

document.addEventListener('click', event => {
  const menu = document.querySelector('.phaseMenu[open]')
  if (menu && !menu.contains(event.target)) menu.open = false
})
start()
