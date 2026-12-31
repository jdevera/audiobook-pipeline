'use strict'

function chapterSettings(id, doc, defaults) {
  const button = document.createElement('button')
  button.className = 'chapterSettings'
  button.setAttribute('aria-label','Chapter listening settings')
  button.innerHTML = icon('settings')
  const dialog = document.createElement('dialog')
  dialog.setAttribute('aria-labelledby','settingsHeading')
  dialog.innerHTML = `<h2 id="settingsHeading">Chapter listening settings</h2>
    <p>These settings apply to this book only. ABP will reuse the audio and replace the current proposal. If a shorter clip misses a heading, ABP tries up to 22 seconds. Unsaved edits will be lost.</p>
    <form>
      <label>Clip length at each file boundary (seconds)
        <input name="clip" type="number" required min="5" max="45" step="any">
      </label>
      <label>Minimum pause after a title (seconds)
        <input name="pause" type="number" required min="0.25" max="5" step="any">
      </label>
      <p class="feedback" role="status"></p>
      <div class="actions">
        <button class="btn primary">Rerun Chapters</button>
        <button type="button" class="link">Cancel</button>
      </div>
    </form>`
  const form = dialog.querySelector('form')
  const error = form.querySelector('.feedback')
  const save = form.querySelector('.primary')
  const current = doc.chapter_settings || doc.chapter_override || defaults
  button.onclick = () => {
    form.elements.clip.value = current.clip_seconds
    form.elements.pause.value = current.title_pause_seconds
    error.textContent = ''
    dialog.showModal()
  }
  form.querySelector('.link').onclick = () => dialog.close()
  const reset = document.createElement('button')
  reset.type = 'button'
  reset.className = 'link'
  reset.textContent = 'Use instance defaults ('+defaults.clip_seconds+' s clips and '+defaults.title_pause_seconds+' s pause)'
  reset.onclick = () => {
    form.elements.clip.value = defaults.clip_seconds
    form.elements.pause.value = defaults.title_pause_seconds
  }
  error.before(reset)
  form.onsubmit = async event => {
    event.preventDefault()
    const clip_seconds = form.elements.clip.valueAsNumber
    const title_pause_seconds = form.elements.pause.valueAsNumber
    const useDefaults = clip_seconds === defaults.clip_seconds && title_pause_seconds === defaults.title_pause_seconds
    save.disabled = true
    try {
      await request('set',{ID:id,Field:'chapter_settings',Value:useDefaults?'\u0000':JSON.stringify({clip_seconds,title_pause_seconds})})
      location.assign('/books/'+encodeURIComponent(id))
    } catch (e) {
      error.textContent = e.message
      save.disabled = false
    }
  }
  document.querySelector('.chapterSummaryHeader').append(button)
  document.body.append(dialog)
}

function chapterReview(panel, doc, q, submit, feedback, canSuggest) {
  const proposal = [...q.marks].sort((a,b) => a.number-b.number)
  const edition = doc.editions?.find(e => e.store === doc.details?.audible?.store && e.asin === doc.details?.audible?.asin)
  const sources = [{name:'ABP recommendation', icon:'circle-check', marks:proposal}]
  const duration = doc.audio?.duration
  const addSource = (name, symbol, list) => {
    if (!list?.length) return
    const marks = list.map((m,i) => ({number:i+1,time:time(m.start),title:m.title}))
    sources.push({name,icon:symbol,marks})
  }
  addSource(doc.chapters?.origin === 'file_joins' ? 'File boundaries' : 'File chapters','file-music',doc.chapters?.list)
  addSource('Audible ' + (edition?.store || '').toUpperCase(),'bookmark',edition?.chapters?.list)
  const flagged = proposal.filter(m => m.doubt)
  const issues = flagged.map(m => '<a class="link" href="#chapter-'+m.number+'">Chapter '+m.number+'</a>').join(' ')
  const summary = '<div class="chapterSummary"><div class="chapterSummaryHeader"><strong>'+text(q.recommendation)+'</strong></div>'+(issues ? '<p>Check '+issues+'</p>' : '')+'</div>'
  const options = sources.map((s,i) => '<label><input type="radio" name="chapterSource" value="'+i+'" '+(i===0?'checked':'')+'>'+text(s.name)+' <span class="markCount">'+s.marks.length+'</span></label>').join('')
  panel.insertAdjacentHTML('beforeend',summary+'<fieldset class="chapterSources"><legend>Chapter list</legend>'+options+'</fieldset><p id="chapterHint"></p><div id="chapterRows"></div><div class="chapterDecision"><p id="chapterOutcome"></p><div class="actions"><button class="btn primary" id="approveList"></button><button class="link" id="editList">Edit full list</button><button class="link" id="resetList">Discard edits</button><a class="link" href="/review">Leave waiting</a></div></div>')
  const rows = element('chapterRows')
  if (!doc.final_chapters?.reason) element('reasons').insertAdjacentHTML('beforeend','<p>ABP did not save comparison scores for this run.</p>')
  panel.querySelector('.chapterSources').insertAdjacentHTML('beforebegin',`
    <div class="localPlayer">
      <label>Play a local M4B <input type="file" accept=".m4b,.m4a,audio/mp4"></label>
      <span>Drop the working book.m4b here or choose it from disk. Audio stays in this browser.</span>
      <div class="dropHint" aria-hidden="true">Drop to play this file</div>
      <div class="playerActions">
        <p role="status"></p>
        <button type="button" class="closeLocal" aria-label="Close local file and use server clips" hidden>${icon('x')}</button>
      </div>
      <div class="chapterNav" hidden>
        <button class="btn previous" aria-label="Previous chapter">${icon('skip-back')} Previous</button>
        <strong aria-live="polite"><span class="markCount"></span><span class="playingTitle"></span></strong>
        <button class="btn next" aria-label="Next chapter">Next ${icon('skip-forward')}</button>
      </div>
      <audio controls hidden></audio>
    </div>`)
  const player = panel.querySelector('.localPlayer')
  const closeLocal = player.querySelector('.closeLocal')
  const nav = player.querySelector('.chapterNav')
  const previous = nav.querySelector('.previous')
  const next = nav.querySelector('.next')
  const currentTitle = nav.querySelector('.playingTitle')
  const currentCount = nav.querySelector('.markCount')
  const showLocal = enabled => {
    local.hidden = nav.hidden = closeLocal.hidden = !enabled
    rows.querySelectorAll('.localTools').forEach(button => button.hidden = !enabled)
  }
  const audioFile = player.querySelector('input')
  const local = player.querySelector('audio')
  const status = player.querySelector('p')
  let fileURL = ''
  const detach = () => {
    local.pause()
    local.removeAttribute('src')
    local.load()
    if (fileURL) URL.revokeObjectURL(fileURL)
    fileURL = ''
    audioFile.value = ''
    showLocal(false)
    status.textContent = ''
    followPlayback()
  }
  const openFile = file => {
    if (!file) return
    stop()
    detach()
    fileURL = URL.createObjectURL(file)
    local.onloadedmetadata = () => {
      if (Math.abs(local.duration-duration)>2 || !Number.isFinite(local.duration)) {
        detach()
        status.textContent = 'This file has a different duration. Choose the working book.m4b.'
        return
      }
      showLocal(true)
      followPlayback()
    }
    local.onerror = () => {detach(); status.textContent = 'This browser could not play the file.'}
    local.src = fileURL
  }
  audioFile.onchange = () => openFile(audioFile.files[0])
  const showDrop = event => {
    if (!event.dataTransfer.types.includes('Files')) return
    event.preventDefault()
    event.dataTransfer.dropEffect = 'copy'
    player.classList.add('dragging')
  }
  const clearDrop = () => player.classList.remove('dragging')
  player.ondragenter = player.ondragover = showDrop
  player.ondragleave = event => {
    if (!player.contains(event.relatedTarget)) clearDrop()
  }
  player.ondragend = clearDrop
  player.ondrop = event => {
    event.preventDefault()
    clearDrop()
    openFile(event.dataTransfer.files[0])
  }
  closeLocal.onclick = () => {
    detach()
    status.textContent = 'Local file closed. Listen now plays clips from the server.'
    audioFile.focus({preventScroll:true})
  }
  local.ontimeupdate = local.onseeked = () => followPlayback(!local.paused)
  local.onplay = local.onpause = () => followPlayback()
  previous.onclick = () => stepChapter(-1)
  next.onclick = () => stepChapter(1)
  const approve = element('approveList')
  const reset = element('resetList')
  const edit = element('editList')
  const action = element('action')
  let selected = 0
  let marks = []
  const drafts = sources.map(s => s.marks.map(m => ({...m})))
  const feedbackByList = sources.map(() => ({}))
  const edits = sources.map(() => [])
  let current = -1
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
  const playable = mark => {
    const at = seconds(mark.time)
    return at >= 0 && at < duration
  }
  const adjacent = direction => {
    for (let i = current + direction; i >= 0 && i < marks.length; i += direction) {
      if (playable(marks[i])) return i
    }
    return -1
  }
  const followPlayback = (scroll = false) => {
    const at = local.currentTime
    const index = local.hidden ? -1 : marks.findLastIndex(mark => {
      const start = seconds(mark.time)
      return start >= 0 && start < duration && start <= at
    })
    const active = rows.querySelector('tr[aria-current]')
    const row = rows.querySelectorAll('tbody tr')[index]
    if (active !== row) {
      active?.removeAttribute('aria-current')
      row?.setAttribute('aria-current','true')
    }
    if (local.hidden) {
      current = -1
      return
    }
    const label = row ? marks[index].title : 'Before the first chapter'
    const count = (index+1)+' / '+marks.length
    if (currentCount.textContent !== count) currentCount.textContent = count
    if (currentTitle.textContent !== label) currentTitle.textContent = label
    status.textContent = local.paused ? time(at)+' / '+time(local.duration) : ''
    current = index
    previous.disabled = adjacent(-1) < 0
    next.disabled = adjacent(1) < 0
    const playhead = local.paused ? 'Set start to playhead: '+time(at) : 'Set start to playhead'
    rows.querySelectorAll('.setHere:hover, .setHere:focus-visible').forEach(button => button.setAttribute('aria-label',playhead))
    if (scroll && row && active !== row && !rows.contains(document.activeElement)) {
      const bounds = row.getBoundingClientRect()
      const top = player.getBoundingClientRect().bottom + 12
      if (bounds.top < top || bounds.bottom > window.innerHeight) {
        row.style.scrollMarginTop = player.offsetHeight + 12 + 'px'
        row.scrollIntoView({block:'start'})
      }
    }
  }
  const playLocal = async at => {
    local.currentTime = at
    followPlayback(true)
    try {
      await local.play()
    } catch (e) {
      if (e.name !== 'AbortError') status.textContent = e.message
    }
  }
  const stepChapter = direction => {
    const index = adjacent(direction)
    if (index >= 0) playLocal(seconds(marks[index].time))
  }
  const comparison = document.createElement('details')
  comparison.className = 'chapterComparison'
  comparison.innerHTML = '<summary class="link">Compare all lists by time</summary><p>Marks within 10 seconds are grouped. A dash means there is no nearby mark.</p>'
  const groups = []
  const originalCount = sources.length
  const events = sources.flatMap((source,index) => source.marks.map(m => ({...m,index}))).sort((a,b) => seconds(a.time)-seconds(b.time))
  for (const mark of events) {
    let group = groups.at(-1)
    if (!group || group[mark.index] || seconds(mark.time)-group.start>10) {
      group = Array(sources.length).fill(null)
      group.start = seconds(mark.time)
      groups.push(group)
    }
    group[mark.index] = mark
  }
  comparison.insertAdjacentHTML('beforeend',table(sources.map(s=>s.name),groups.map(group=>group.map(m=>m ? [m.time,m.title] : '—'))))
  panel.querySelector('.chapterSources').before(comparison)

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
      row.querySelectorAll('.play').forEach(button => button.disabled = !playable(marks[i]))
      row.querySelector('.before').disabled = !playable(marks[i]) || start === 0
      const undo = row.querySelector('.undo')
      const last = edits[selected][i]?.at(-1)
      undo.hidden = !last
      if (last) undo.setAttribute('aria-label','Undo last edit: restore '+(last.field === 'time' ? 'start' : 'title')+' to '+last.value)
      row.querySelector('.setHere').disabled = i === 0
      row.querySelectorAll('.nudge').forEach(button => {
        const shifted = start + Number(button.dataset.shift)
        button.disabled = i === 0 || !(shifted >= 0 && shifted < duration)
      })
      const group = groups.find(g => g[selected]?.number === i+1)
      const nearby = row.querySelector('.nearby')
      if (nearby) {
        nearby.innerHTML = group.flatMap((m,j) => {
          if (j === selected || !m || !Number.isFinite(start)) return []
          const delta = seconds(m.time)-start
          const source = sources[j]
          const offset = (delta>0?'+':'')+delta.toFixed(3)+' s'
          return [`<span>${icon(source.icon)}<b>${text(source.name)}</b><span>${text(m.title)}</span><span class="offset">${offset}</span></span>`]
        }).join('')
      }
    })
  }
  const editMark = (index, field, value, remember = true) => {
    if (marks[index][field] === value) return
    if (remember) {
      edits[selected][index] ??= []
      edits[selected][index].push({field,value:marks[index][field]})
    }
    marks[index][field] = value
    update()
    followPlayback()
  }
  const render = () => {
    stop()
    rows.innerHTML = `<table class="dataTable chapterTable">
      <thead><tr><th>#</th><th>Start</th><th>Duration</th><th>Title</th><th>Audio</th></tr></thead>
      <tbody>${marks.map((m,i) => `
        <tr id="chapter-${i+1}">
          <td data-label="Chapter">${i+1}</td>
          <td data-label="Start"><input aria-label="Start of chapter ${i+1}" value="${text(m.time)}"></td>
          <td data-label="Duration"><output></output></td>
          <td data-label="Title">
            <input aria-label="Title of chapter ${i+1}" value="${text(m.title)}">
            ${m.doubt ? '<div class="chapterNote">'+text(m.doubt)+'</div>' : ''}
            ${m.heard && !m.doubt?.includes(m.heard) ? '<small class="heard">'+icon('message-square')+'Heard “'+text(m.heard)+'”</small>' : ''}
          </td>
          <td data-label="Audio">
            <div class="chapterControls">
              <button class="play" aria-label="Listen from the chapter mark">${icon('play')}</button>
              <button class="play before" aria-label="Listen from 3 seconds before the mark">${icon('rewind')}</button>
              <div class="localTools" ${local.hidden?'hidden':''}>
                <button class="setHere" aria-label="Set start to playhead">${icon('locate-fixed')}</button>
                <button class="nudge" data-shift="-0.1" aria-label="Move start 100 ms earlier">${icon('minus')}</button>
                <button class="nudge" data-shift="0.1" aria-label="Move start 100 ms later">${icon('plus')}</button>
              </div>
              ${canSuggest ? '<button class="markFeedback" aria-expanded="false" aria-label="Feedback for chapter '+(i+1)+'">'+icon('message-square')+'</button>' : ''}
              <button class="undo" aria-label="Undo last edit" hidden>${icon('undo-2')}</button>
            </div>
            <div class="clip"></div>
          </td>
        </tr>`).join('')}</tbody></table>`
    rows.querySelectorAll('tbody tr').forEach((row,i) => {
      const [start,title] = row.querySelectorAll('input')
      const titleCell = title.parentElement
      if (selected < originalCount) titleCell.insertAdjacentHTML('beforeend','<small class="nearby"></small>')
      if (canSuggest) {
        const note = document.createElement('input')
        const toggle = row.querySelector('.markFeedback')
        note.hidden = true
        note.placeholder = 'What should the model change?'
        note.setAttribute('aria-label','Feedback for chapter '+(i+1))
        note.value = feedbackByList[selected][i+1] || ''
        const indicate = () => toggle.classList.toggle('hasNote',Boolean(note.value.trim()))
        indicate()
        note.oninput = () => {
          feedbackByList[selected][i+1] = note.value
          indicate()
        }
        toggle.onclick = () => {
          note.hidden = !note.hidden
          toggle.setAttribute('aria-expanded',String(!note.hidden))
          if (!note.hidden) note.focus()
        }
        titleCell.append(note)
      }
      for (const [input,field] of [[start,'time'],[title,'title']]) {
        let first = true
        input.onfocus = () => {first = true}
        input.oninput = () => {
          if (field === 'time') stop()
          editMark(i,field,input.value,first)
          first = false
        }
      }
      row.querySelector('.undo').onclick = () => {
        const last = edits[selected][i]?.pop()
        if (!last) return
        const input = last.field === 'time' ? start : title
        input.value = last.value
        editMark(i,last.field,last.value,false)
        if (!local.hidden && last.field === 'time' && playable(marks[i])) {
          local.currentTime = seconds(last.value)
          followPlayback()
        }
      }
      const setStart = at => {
        if (!(at >= 0 && at < duration)) return
        start.value = time(at)
        editMark(i,'time',start.value)
      }
      const setHere = row.querySelector('.setHere')
      setHere.onmouseenter = setHere.onfocus = () => setHere.setAttribute('aria-label',local.paused ? 'Set start to playhead: '+time(local.currentTime) : 'Set start to playhead')
      setHere.onclick = () => setStart(local.currentTime)
      row.querySelectorAll('.nudge').forEach(button => button.onclick = () => {
        const at = seconds(start.value) + Number(button.dataset.shift)
        if (!(at>=0 && at<duration)) return
        setStart(at)
        local.currentTime = at
      })
      row.querySelectorAll('.play').forEach(button => button.onclick = async () => {
        stop()
        const target = row.querySelector('.clip')
        playing = target
        const at = seconds(marks[i].time)
        const from = button.classList.contains('before') ? Math.max(0,at-3) : at
        if (!local.hidden) {
          await playLocal(from)
          return
        }
        target.textContent = 'Fetching audio…'
        try {
          const encoded = await request('clip',{ID:q.id,At:at})
          if (playing !== target) return
          const bytes = Uint8Array.from(atob(encoded),ch => ch.charCodeAt(0))
          const audio = document.createElement('audio')
          audio.controls = true
          audio.currentTime = from-Math.max(0,at-3)
          clipURL = URL.createObjectURL(new Blob([bytes],{type:'audio/wav'}))
          audio.src = clipURL
          const position = document.createElement('small')
          audio.ontimeupdate = () => {position.textContent = time(Math.max(0,at-3)+audio.currentTime)+' near the mark at '+time(at)}
          target.replaceChildren(position,audio)
          await audio.play()
        } catch (e) {if (playing === target) target.textContent = e.message}
      })
    })
    update()
    followPlayback()
  }
  const select = index => {
    selected = index
    marks = drafts[index]
    element('chapterHint').textContent = (index ? 'Check these times against the audio before using them. ' : '')+'Edit a start time or title directly. Play starts at the mark. Rewind starts 3 seconds earlier.'
    panel.querySelector('.chapterSummary').hidden = index !== 0
    render()
  }
  panel.querySelectorAll('[name=chapterSource]').forEach(input => input.onchange = () => select(Number(input.value)))
  reset.onclick = () => {
    edits[selected] = []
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
  if (canSuggest) {
    const model = document.createElement('section')
    model.className = 'actionForm'
    model.innerHTML = '<h3>Revise with a model</h3><label>Feedback on the whole list<textarea></textarea></label><p>Send the chapter lists, transcripts, times and your feedback to the configured model. Audio stays here.</p><button class="btn">Suggest a new list</button><div role="status"></div>'
    panel.querySelector('.chapterDecision').before(model)
    const button = model.querySelector('button')
    const result = model.querySelector('[role=status]')
    button.onclick = async () => {
      button.disabled = true
      result.textContent = 'Preparing a suggestion…'
      const input = {draft:serialize(marks),notes:model.querySelector('textarea').value,mark_notes:feedbackByList[selected]}
      try {
        const advice = await request('chapters/suggest',{ID:q.id,Feedback:input})
        result.replaceChildren()
        const explanation = document.createElement('p')
        explanation.textContent = advice.explanation
        const review = document.createElement('button')
        review.className = 'btn'
        review.textContent = 'Review suggested list'
        review.onclick = () => {
          const suggested = advice.list.trim().split('\n').map((line,i) => {
            const offset = line.indexOf(' ')
            return {number:i+1,time:line.slice(0,offset),title:line.slice(offset+1)}
          })
          const index = sources.length
          sources.push({name:'Model suggestion',icon:'message-square',marks:suggested})
          drafts.push(suggested.map(m=>({...m})))
          feedbackByList.push({})
          edits.push([])
          const label = document.createElement('label')
          label.innerHTML = '<input type="radio" name="chapterSource" value="'+index+'">Model suggestion <span class="markCount">'+suggested.length+'</span>'
          const radio = label.querySelector('input')
          radio.onchange = () => select(index)
          panel.querySelector('.chapterSources').append(label)
          radio.click()
          label.scrollIntoView({block:'nearest'})
          review.remove()
        }
        result.append(explanation,review)
      } catch (e) {result.textContent = e.message}
      finally {button.disabled = false}
    }
  }
  select(0)
}
