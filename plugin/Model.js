.pragma library

// Pure helpers shared by the panel. They mirror internal/task in the Go
// binary: the binary owns every write, the plugin only reads the cache.

var MAX_TASKS = 500
var MAX_TEXT = 500

function startOfToday(now) {
  var d = new Date(now)
  d.setHours(0, 0, 0, 0)
  return d.getTime()
}

// Parse the cache file into the visible list: open tasks by order, then
// tasks checked today by order. Tasks checked before today are hidden even
// if the binary hasn't cleared them yet, so they never flash on open.
function visibleTasks(raw, now) {
  var data
  try { data = JSON.parse(raw || "{}") } catch (e) { return [] }
  var list = data && Array.isArray(data.tasks) ? data.tasks : []
  var cutoff = startOfToday(now)
  var open = [], done = []
  for (var i = 0; i < list.length && i < MAX_TASKS; i++) {
    var t = list[i]
    if (!t || typeof t.id !== "string" || t.deleted === true) continue
    var item = {
      id: t.id,
      text: String(t.text || "").slice(0, MAX_TEXT),
      done: t.done === true,
      order: Number(t.order) || 0,
      createdAt: Number(t.createdAt) || 0,
      dirty: t.dirty === true
    }
    if (item.done) {
      if ((Number(t.doneAt) || 0) < cutoff) continue
      done.push(item)
    } else {
      open.push(item)
    }
  }
  var byOrder = function(a, b) { return a.order - b.order || a.createdAt - b.createdAt }
  open.sort(byOrder)
  done.sort(byOrder)
  return open.concat(done)
}

function openCount(tasks) {
  var n = 0
  for (var i = 0; i < tasks.length; i++) if (!tasks[i].done) n++
  return n
}

function indexOfId(tasks, id) {
  for (var i = 0; i < tasks.length; i++) if (tasks[i].id === id) return i
  return -1
}

function clamp(i, n) {
  if (n <= 0) return 0
  return Math.max(0, Math.min(n - 1, i))
}
