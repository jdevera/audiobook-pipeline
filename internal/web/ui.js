'use strict'

// Lucide 1.97.0. See THIRD-PARTY.md for the ISC license.
const icons = {
  'circle-check': '<circle cx="12" cy="12" r="10"/><path d="m16 9-5.5 5.5L8 12"/>',
  'circle-minus': '<circle cx="12" cy="12" r="10"/><path d="M8 12h8"/>',
  'circle-question-mark': '<circle cx="12" cy="12" r="10"/><path d="M9 9.5a3 2.5 0 0 1 6 0c0 2-2 2-3 3.5M12 17h.01"/>',
  ellipsis: '<circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/><circle cx="5" cy="12" r="1"/>'
}

function icon(name) {
  return '<svg class="uiIcon" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">' + icons[name] + '</svg>'
}

function comparisonResult(value) {
  const states = {
    'Agrees': ['green','circle-check'],
    'Differs': ['warn','circle-minus'],
    'Partial match': ['warn','circle-minus'],
    'Unknown': ['muted','circle-question-mark']
  }
  const state = Object.hasOwn(states,value) ? states[value] : null
  if (!state) return text(value)
  return '<span class="result ' + state[0] + '">' + icon(state[1]) + text(value) + '</span>'
}

function actionMenu(parent) {
  const container = document.createElement('div')
  container.className = 'actionMenu'
  container.innerHTML = '<button type="button" class="link" aria-expanded="false" aria-controls="extraActions">More actions ' + icon('ellipsis') + '</button><div id="extraActions" hidden></div>'
  parent.append(container)
  const trigger = container.firstElementChild
  const menu = container.lastElementChild
  const toggle = open => {
    menu.hidden = !open
    trigger.setAttribute('aria-expanded',String(open))
  }
  trigger.onclick = () => toggle(menu.hidden)
  container.onkeydown = event => {
    if (event.key === 'Escape' && !menu.hidden) {
      toggle(false)
      trigger.focus()
    }
  }
  container.onfocusout = event => {
    if (!container.contains(event.relatedTarget)) toggle(false)
  }
  menu.onclick = () => toggle(false)
  return menu
}
