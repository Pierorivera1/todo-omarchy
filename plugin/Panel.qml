import QtQuick
import Quickshell
import Quickshell.Io
import qs.Commons
import qs.Commons as Commons
import qs.Ui
import "Model.js" as Model

// To-do bar widget + keyboard panel.
//
// The plugin never writes data and never touches the network itself. It
// reads the cache the `todo` binary keeps (~/.local/share/todo/todos.json),
// watches it for changes (no polling), and runs the binary for every edit:
//   edits   → `todo --no-push <cmd>`, one at a time, saved locally at once
//   1.5s after the last edit, or on close → `todo push`
//   on open → `todo sync` (pull + merge + push)
// so the shell holds no AWS credentials and a slow network never blocks a key.
//
// Keys (vim style): i insert · j/k move · J/K (or Ctrl+J/K) reorder ·
// Space/Enter check · d (or x) delete · u undo · g/G top/bottom · Esc/q close.
Panel {
  id: root
  moduleName: "pierooo.todo"
  ipcTarget: "pierooo.todo"

  readonly property string binary: String(setting("binary", "todo") || "todo")
  readonly property bool hideWhenEmpty: setting("hideWhenEmpty", false) === true
  readonly property string dataHome: Quickshell.env("XDG_DATA_HOME") || (Quickshell.env("HOME") + "/.local/share")
  readonly property string cachePath: dataHome + "/todo/todos.json"
  readonly property string glyph: ""

  property var tasks: []
  property int cursor: 0
  property string followId: ""
  property bool inserting: false
  property bool syncFailed: false
  property var queue: []
  property string netPending: ""

  readonly property int openCount: Model.openCount(tasks)
  readonly property real openPanelIndicatorWidth: button.labelWidth

  Commons.Translations { id: strings; directory: Qt.resolvedUrl("i18n") }

  // ---- Data ---------------------------------------------------------------

  FileView {
    id: cacheFile
    path: root.cachePath
    watchChanges: true
    printErrors: false
    onLoaded: root.applyRaw(text())
    // text() is stale inside the change signal; reload, then parse in onLoaded.
    onFileChanged: reload()
    onLoadFailed: root.applyRaw("")
  }

  function applyRaw(raw) {
    tasks = Model.visibleTasks(raw, Date.now())
    if (followId !== "") {
      var i = Model.indexOfId(tasks, followId)
      if (i >= 0) cursor = i
      followId = ""
    }
    cursor = Model.clamp(cursor, tasks.length)
  }

  // ---- Running the binary ---------------------------------------------------

  // Local edits, strictly in order (J J J must land as three moves).
  function run(args) {
    queue = queue.concat([args])
    pump()
  }

  function pump() {
    if (editProc.running || queue.length === 0) return
    var next = queue[0]
    queue = queue.slice(1)
    editProc.command = [root.binary, "--no-push"].concat(next)
    editProc.running = true
  }

  Process {
    id: editProc
    stderr: StdioCollector {
      waitForEnd: true
      onStreamFinished: {
        var msg = String(text || "").trim()
        if (msg !== "") console.warn("pierooo.todo:", msg)
      }
    }
    onExited: function(exitCode) {
      pushTimer.restart()
      Qt.callLater(root.pump)
    }
  }

  // Network work (push/sync) runs beside edits; the binary's file lock and
  // last-write-wins merge make the two safe to overlap.
  function runNet(cmd) {
    if (netProc.running) {
      if (cmd === "sync" || netPending === "") netPending = cmd
      return
    }
    netProc.command = [root.binary, cmd]
    netProc.running = true
  }

  Process {
    id: netProc
    onExited: function(exitCode) {
      root.syncFailed = exitCode !== 0
      if (root.netPending !== "") {
        var next = root.netPending
        root.netPending = ""
        Qt.callLater(function() { root.runNet(next) })
      }
    }
  }

  Timer {
    id: pushTimer
    interval: 1500
    onTriggered: root.runNet("push")
  }

  onOpenedChanged: {
    inserting = false
    if (opened) {
      cursor = 0
      cacheFile.reload()
      runNet("sync")
    } else if (pushTimer.running) {
      pushTimer.stop()
      runNet("push")
    }
  }

  // ---- Actions ----------------------------------------------------------------

  function current() {
    return tasks.length > 0 ? tasks[Model.clamp(cursor, tasks.length)] : null
  }

  function moveCursor(delta) {
    cursor = Model.clamp(cursor + delta, tasks.length)
  }

  function toggleCurrent() {
    var t = current()
    if (t) run(["toggle", t.id])
  }

  function deleteCurrent() {
    var t = current()
    if (t) run(["rm", t.id])
  }

  function moveCurrent(dir) {
    var t = current()
    if (!t) return
    followId = t.id
    run(["move", t.id, dir > 0 ? "down" : "up"])
  }

  function undo() {
    run(["undo"])
  }

  function addTask(text) {
    var clean = String(text || "").trim()
    if (clean === "") return
    cursor = 0
    run(["add", clean])
  }

  function startInsert() {
    inserting = true
    Qt.callLater(function() {
      var c = panel.loadedContent
      if (c && c.input) c.input.forceActiveFocus()
    })
  }

  function stopInsert() {
    inserting = false
    var c = panel.loadedContent
    if (c) {
      if (c.input) c.input.text = ""
      c.forceActiveFocus()
    }
  }

  // ---- Bar button -------------------------------------------------------------

  visible: !hideWhenEmpty || openCount > 0 || opened
  implicitWidth: visible ? button.implicitWidth : 0
  implicitHeight: button.implicitHeight

  WidgetButton {
    id: button
    anchors.fill: parent
    bar: root.bar
    text: root.openCount > 0
      ? root.glyph + " " + Commons.I18n.formatNumber(root.openCount)
      : root.glyph
    labelVisible: true
    hasVisualContent: true
    tooltipText: strings.tn("todo.tooltip", root.openCount).arg(Commons.I18n.formatNumber(root.openCount))
    onPressed: function(b) { root.toggle() }
  }

  // ---- Panel --------------------------------------------------------------------

  component PlainText: Text {
    textFormat: Text.PlainText
    font.family: Style.font.family
    color: Commons.Color.popups.text
  }

  component SectionLabel: PlainText {
    color: Commons.Color.muted
    font.pixelSize: Style.font.caption
    font.bold: true
    font.letterSpacing: 1.1
  }

  KeyboardPanel {
    id: panel
    anchorItem: button
    owner: root
    bar: root.bar
    open: root.opened
    focusTarget: panel.loadedContent
    contentWidth: panel.fittedContentWidth(Style.space(320))
    contentHeight: panel.fittedContentHeight(panel.loadedContentHeight)

    content: PanelKeyCatcher {
      id: keyCatcher
      property alias input: input
      anchors.fill: parent
      implicitHeight: column.implicitHeight
      reorderable: true
      blocked: input.activeFocus

      onMoveRequested: function(dx, dy) { if (dy !== 0) root.moveCursor(dy) }
      onReorderRequested: function(dy) { root.moveCurrent(dy) }
      onActivateRequested: root.toggleCurrent()
      onDeleteRequested: root.deleteCurrent()
      onCloseRequested: root.close()
      onTabRequested: function(direction) { root.switchPanel(direction) }
      onTextKey: function(t, modifiers) {
        if (modifiers & (Qt.ControlModifier | Qt.AltModifier | Qt.MetaModifier)) return
        if (t === "i") root.startInsert()
        else if (t === "d") root.deleteCurrent()
        else if (t === "u") root.undo()
        else if (t === "J") root.moveCurrent(1)
        else if (t === "K") root.moveCurrent(-1)
        else if (t === "g") root.cursor = 0
        else if (t === "G") root.cursor = Math.max(0, root.tasks.length - 1)
        else if (t === "q") root.close()
      }

      // Keep the cursor row in view when the list scrolls.
      Connections {
        target: root
        function onCursorChanged() { Qt.callLater(keyCatcher.revealCursor) }
      }

      function revealCursor() {
        var item = rows.itemAt(root.cursor)
        if (!item) return
        var top = item.y
        var bottom = item.y + item.height
        if (top < scroller.contentY) scroller.contentY = top
        else if (bottom > scroller.contentY + scroller.height)
          scroller.contentY = bottom - scroller.height
      }

      Column {
        id: column
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.top: parent.top
        spacing: Style.space(10)

        Item {
          width: parent.width
          height: tag.implicitHeight

          PlainText {
            id: tag
            text: strings.t("todo.tag")
            color: "#de6145"  // fixed orange from the mockup, not the theme
            font.pixelSize: Style.font.caption
            font.bold: true
            font.letterSpacing: 1.2
          }

          PlainText {
            anchors.right: parent.right
            anchors.verticalCenter: tag.verticalCenter
            visible: root.syncFailed
            text: strings.t("todo.offline")
            color: Commons.Color.muted
            font.pixelSize: Style.font.caption
          }
        }

        TextField {
          id: input
          width: parent.width
          visible: root.inserting
          placeholderText: strings.t("todo.placeholder")
          font.family: Style.font.family
          font.pixelSize: Style.font.body
          maximumLength: Model.MAX_TEXT
          onAccepted: {
            var value = text
            text = ""
            if (value.trim() === "") root.stopInsert()
            else root.addTask(value)
          }
          Keys.onEscapePressed: function(event) {
            root.stopInsert()
            event.accepted = true
          }
        }

        PlainText {
          visible: root.tasks.length === 0 && !root.inserting
          text: strings.t("todo.empty")
          color: Commons.Color.muted
          font.pixelSize: Style.font.body
        }

        Flickable {
          id: scroller
          width: parent.width
          visible: root.tasks.length > 0
          height: Math.min(list.implicitHeight, Style.space(420))
          contentHeight: list.implicitHeight
          clip: true
          interactive: contentHeight > height
          boundsBehavior: Flickable.StopAtBounds

          Column {
            id: list
            width: scroller.width
            spacing: Style.space(2)

            Repeater {
              id: rows
              model: root.tasks

              delegate: Column {
                id: rowRoot
                required property var modelData
                required property int index
                readonly property bool selected: index === root.cursor
                readonly property bool firstOfSection: index === 0
                  || root.tasks[index - 1].done !== modelData.done

                width: list.width
                spacing: Style.space(4)

                SectionLabel {
                  visible: rowRoot.firstOfSection
                  topPadding: rowRoot.modelData.done && rowRoot.index > 0 ? Style.space(8) : 0
                  bottomPadding: Style.space(2)
                  text: rowRoot.modelData.done ? strings.t("todo.doneToday") : strings.t("todo.open")
                }

                Rectangle {
                  width: parent.width
                  height: Math.max(Style.space(30), label.implicitHeight + Style.space(12))
                  radius: Style.cornerRadius
                  color: rowRoot.selected
                    ? Style.selectedFillFor(Commons.Color.foreground, Commons.Color.accent)
                    : rowMouse.containsMouse
                      ? Style.hoverFillFor(Commons.Color.foreground, Commons.Color.accent)
                      : "transparent"
                  border.width: rowRoot.selected ? 1 : 0
                  border.color: Commons.Color.accent

                  MouseArea {
                    id: rowMouse
                    anchors.fill: parent
                    hoverEnabled: true
                    onClicked: root.cursor = rowRoot.index
                  }

                  Rectangle {
                    id: box
                    x: Style.space(8)
                    anchors.verticalCenter: parent.verticalCenter
                    width: Style.space(12)
                    height: width
                    color: rowRoot.modelData.done ? Commons.Color.accent : "transparent"
                    border.width: 1
                    border.color: Commons.Color.accent

                    MouseArea {
                      anchors.fill: parent
                      anchors.margins: -Style.space(6)
                      cursorShape: Qt.PointingHandCursor
                      onClicked: {
                        root.cursor = rowRoot.index
                        root.toggleCurrent()
                      }
                    }
                  }

                  PlainText {
                    id: label
                    anchors.left: box.right
                    anchors.leftMargin: Style.space(9)
                    anchors.right: parent.right
                    anchors.rightMargin: Style.space(8)
                    anchors.verticalCenter: parent.verticalCenter
                    text: rowRoot.modelData.text
                    wrapMode: Text.Wrap
                    font.pixelSize: Style.font.title
                    font.strikeout: rowRoot.modelData.done
                    color: rowRoot.modelData.done ? Commons.Color.muted : Commons.Color.popups.text
                  }
                }
              }
            }
          }
        }
      }
    }
  }
}
