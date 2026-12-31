'use strict'

function chapterReview(panel, doc, q, submit, feedback) {
  const proposal = [...q.marks].sort((a,b) => a.number-b.number)
  const edition = doc.editions?.find(e => e.store === doc.details?.audible?.store && e.asin === doc.details?.audible?.asin)
  const sources = [{name:'ABP recommendation', marks:proposal}]
  const duration = doc.audio?.duration
  const addSource = (name, list) => {
    if (!list?.length) return
    const marks = list.map((m,i) => ({number:i+1,time:time(m.start),title:m.title}))
    sources.push({name,marks})
  }
  addSource(doc.chapters?.origin === 'file_joins' ? 'File boundaries' : 'File chapters',doc.chapters?.list)
  addSource('Audible ' + (edition?.store || '').toUpperCase(),edition?.chapters?.list)
  const flagged = proposal.filter(m => m.doubt)
  const issues = flagged.map(m => '<a class="link" href="#chapter-'+m.number+'">Chapter '+m.number+'</a>').join(' · ')
  const summary = '<div class="chapterSummary"><strong>'+text(q.recommendation)+'</strong>'+(issues ? '<p>Check '+issues+'</p>' : '')+'</div>'
  const options = sources.map((s,i) => '<label><input type="radio" name="chapterSource" value="'+i+'" '+(i===0?'checked':'')+'>'+text(s.name)+' · '+s.marks.length+'</label>').join('')
  panel.insertAdjacentHTML('beforeend',summary+'<fieldset class="chapterSources"><legend>Chapter list</legend>'+options+'</fieldset><p id="chapterHint"></p><div id="chapterRows"></div><div class="chapterDecision"><p id="chapterOutcome"></p><div class="actions"><button class="btn primary" id="approveList"></button><button class="link" id="editList">Edit full list</button><button class="link" id="resetList">Discard edits</button><a class="link" href="/review">Leave waiting</a></div></div>')
  const rows = element('chapterRows')
  const approve = element('approveList')
  const reset = element('resetList')
  const edit = element('editList')
  const action = element('action')
  let selected = 0
  let marks = []
  const drafts = sources.map(s => s.marks.map(m => ({...m})))
  let playing = null
  let clipURL = ''
  const stop = () => {
    if (playing) {
      playing.querySelector('audio')?.pause()
      playing.replaceChildren()
    }
    if (clipURL) URL.revokeObjectURL(clipURL)
    playing = null
    clipURL = ''
  }
  const seconds = stamp => {
    const parts = /^(\d{2,}):([0-5]\d):([0-5]\d\.\d{3})$/.exec(stamp)
    return parts ? Number(parts[1])*3600 + Number(parts[2])*60 + Number(parts[3]) : NaN
  }
  const serialize = list => list.map(m => m.time+' '+m.title).join('\n')
  const update = () => {
    const changed = serialize(marks) !== serialize(proposal)
    const edited = serialize(marks) !== serialize(sources[selected].marks)
    reset.hidden = !edited
    approve.textContent = changed ? 'Preview changes' : 'Accept all '+marks.length+' chapters'
    element('chapterOutcome').textContent = changed
      ? 'Preview the differences first. Applying them approves the entire list and starts the checks before import.'
      : 'ABP will keep these titles and start times, then check the book for import.'+(flagged.length ? ' This includes the flagged chapters.' : '')
    action.replaceChildren()
    feedback.textContent = ''
    rows.querySelectorAll('tbody tr').forEach((row,i) => {
      const start = seconds(marks[i].time)
      const end = marks[i+1] ? seconds(marks[i+1].time) : duration
      row.querySelector('output').textContent = end > start ? time(end-start) : '—'
      row.querySelector('.play').disabled = !(start >= 0 && start < duration)
    })
  }
  const render = () => {
    stop()
    rows.innerHTML = '<table class="dataTable chapterTable"><thead><tr><th>#</th><th>Start</th><th>Duration</th><th>Title</th><th>Audio</th></tr></thead><tbody>'+marks.map((m,i) =>
      '<tr id="chapter-'+(i+1)+'"><td data-label="Chapter">'+(i+1)+'</td><td data-label="Start"><input aria-label="Start of chapter '+(i+1)+'" value="'+text(m.time)+'"></td><td data-label="Duration"><output></output></td><td data-label="Title"><input aria-label="Title of chapter '+(i+1)+'" value="'+text(m.title)+'">'+(m.doubt ? '<div class="chapterNote">'+text(m.doubt)+'</div>' : '')+(m.heard && !m.doubt?.includes(m.heard) ? '<small>Heard “'+text(m.heard)+'”</small>' : '')+'</td><td data-label="Audio"><button class="link play">Listen</button><div class="clip"></div></td></tr>').join('')+'</tbody></table>'
    rows.querySelectorAll('tbody tr').forEach((row,i) => {
      const [start,title] = row.querySelectorAll('input')
      start.oninput = () => {stop(); marks[i].time = start.value; update()}
      title.oninput = () => {marks[i].title = title.value; update()}
      row.querySelector('.play').onclick = async () => {
        stop()
        const target = row.querySelector('.clip')
        playing = target
        const at = seconds(marks[i].time)
        target.textContent = 'Fetching audio…'
        try {
          const encoded = await request('clip',{ID:q.id,At:at})
          if (playing !== target) return
          const bytes = Uint8Array.from(atob(encoded),ch => ch.charCodeAt(0))
          const audio = document.createElement('audio')
          audio.controls = true
          clipURL = URL.createObjectURL(new Blob([bytes],{type:'audio/wav'}))
          audio.src = clipURL
          const position = document.createElement('small')
          audio.ontimeupdate = () => {position.textContent = time(Math.max(0,at-3)+audio.currentTime)+' · Mark '+time(at)}
          target.replaceChildren(position,audio)
          await audio.play()
        } catch (e) {if (playing === target) target.textContent = e.message}
      }
    })
    update()
  }
  const select = index => {
    selected = index
    marks = drafts[index]
    element('chapterHint').textContent = (index ? 'Original marks before alignment. Listen before using these times. ' : '')+'Edit a start time or title directly. Listen plays up to eight seconds around the mark.'
    panel.querySelector('.chapterSummary').hidden = index !== 0
    render()
  }
  panel.querySelectorAll('[name=chapterSource]').forEach(input => input.onchange = () => select(Number(input.value)))
  reset.onclick = () => {
    drafts[selected] = sources[selected].marks.map(m => ({...m}))
    select(selected)
  }
  approve.onclick = () => {
    const value = serialize(marks)
    if (value === serialize(proposal)) submit({Action:'yes'})
    else submit({Action:'edit',Value:value},true)
  }
  edit.onclick = () => {
    action.innerHTML = '<form class="actionForm"><label>One chapter per line, with time and title<textarea required></textarea></label><button class="btn primary">Preview changes</button> <button type="button" class="link">Go back</button></form>'
    const form = action.querySelector('form')
    form.querySelector('textarea').value = serialize(marks)
    form.querySelector('[type=button]').onclick = () => action.replaceChildren()
    form.onsubmit = event => {
      event.preventDefault()
      submit({Action:'edit',Value:form.querySelector('textarea').value},true)
    }
    action.scrollIntoView({block:'nearest'})
  }
  select(0)
}
