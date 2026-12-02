import QtQuick
import QtQuick.Layouts
import org.kde.plasma.plasmoid
import org.kde.plasma.core as PlasmaCore
import org.kde.plasma.components as PlasmaComponents3
import org.kde.plasma.extras as PlasmaExtras
import org.kde.plasma.plasma5support as P5Support
import org.kde.kirigami as Kirigami

PlasmoidItem {
    id: root

    property var report: null
    property string error: ""
    property bool busy: false
    property string infraState: report ? report.status : (error ? "fail" : "pending")
    property string lastRun: ""

    function stateColor(s) {
        if (s === "ok") return Kirigami.Theme.positiveTextColor
        if (s === "warn") return Kirigami.Theme.neutralTextColor
        if (s === "fail") return Kirigami.Theme.negativeTextColor
        return Kirigami.Theme.disabledTextColor
    }
    function verdict() {
        if (error) return "Błąd: " + error
        if (!report) return "Sprawdzanie…"
        if (report.status === "fail") return "SĄ PROBLEMY"
        if (report.status === "warn") return "OSTRZEŻENIA"
        return "WSZYSTKO OK"
    }
    function counts() {
        if (!report) return ""
        return "OK: " + report.counts.ok + "  WARN: " + report.counts.warn + "  FAIL: " + report.counts.fail
    }
    function quote(s) { return "'" + s.replace(/'/g, "'\\''") + "'" }
    function refresh() {
        if (busy) return
        busy = true
        let cmd = quote(Plasmoid.configuration.command) + " --json"
        if (Plasmoid.configuration.configFile !== "")
            cmd += " -c " + quote(Plasmoid.configuration.configFile)
        exec.connectSource(cmd)
    }

    P5Support.DataSource {
        id: exec
        engine: "executable"
        connectedSources: []
        onNewData: (source, data) => {
            disconnectSource(source)
            root.busy = false
            root.lastRun = Qt.formatTime(new Date(), "HH:mm")
            const out = data["stdout"] || ""
            try {
                root.report = JSON.parse(out)
                root.error = ""
            } catch (e) {
                root.report = null
                const err = (data["stderr"] || "").trim()
                root.error = err !== "" ? err.split("\n")[0] : "brak odpowiedzi programu (kod " + data["exit code"] + ")"
            }
        }
    }

    Timer {
        interval: Math.max(1, Plasmoid.configuration.interval) * 60000
        running: true
        repeat: true
        triggeredOnStart: true
        onTriggered: root.refresh()
    }

    Plasmoid.icon: "network-server"
    Plasmoid.status: infraState === "fail" ? PlasmaCore.Types.NeedsAttentionStatus : PlasmaCore.Types.ActiveStatus
    toolTipMainText: "Platform State — " + verdict()
    toolTipSubText: counts() + (lastRun ? "\nsprawdzono " + lastRun : "")

    Plasmoid.contextualActions: [
        PlasmaCore.Action {
            text: "Odśwież"
            icon.name: "view-refresh"
            onTriggered: root.refresh()
        }
    ]

    compactRepresentation: MouseArea {
        onClicked: root.expanded = !root.expanded
        Kirigami.Icon {
            id: icon
            anchors.fill: parent
            source: "network-server"
            active: parent.containsMouse
        }
        Rectangle {
            width: Math.max(6, Math.round(icon.width * 0.38))
            height: width
            radius: width / 2
            anchors.right: icon.right
            anchors.bottom: icon.bottom
            color: root.stateColor(root.infraState)
            border.color: Kirigami.Theme.backgroundColor
            border.width: 1
        }
        hoverEnabled: true
    }

    fullRepresentation: PlasmaExtras.Representation {
        Layout.minimumWidth: Kirigami.Units.gridUnit * 22
        Layout.minimumHeight: Kirigami.Units.gridUnit * 18
        Layout.preferredWidth: Kirigami.Units.gridUnit * 30
        Layout.preferredHeight: Kirigami.Units.gridUnit * 28

        header: PlasmaExtras.PlasmoidHeading {
            RowLayout {
                anchors.fill: parent
                Rectangle {
                    width: Kirigami.Units.gridUnit * 0.7
                    height: width
                    radius: width / 2
                    color: root.stateColor(root.infraState)
                }
                ColumnLayout {
                    spacing: 0
                    Layout.fillWidth: true
                    PlasmaExtras.Heading {
                        level: 4
                        text: root.verdict()
                        color: root.stateColor(root.infraState)
                        elide: Text.ElideRight
                        Layout.fillWidth: true
                    }
                    PlasmaComponents3.Label {
                        text: root.counts() + (root.lastRun ? "  ·  " + root.lastRun : "")
                        opacity: 0.7
                        font: Kirigami.Theme.smallFont
                    }
                }
                PlasmaComponents3.BusyIndicator {
                    visible: root.busy
                    Layout.preferredWidth: Kirigami.Units.iconSizes.medium
                    Layout.preferredHeight: Kirigami.Units.iconSizes.medium
                }
                PlasmaComponents3.ToolButton {
                    icon.name: "view-refresh"
                    enabled: !root.busy
                    onClicked: root.refresh()
                    PlasmaComponents3.ToolTip { text: "Odśwież" }
                }
            }
        }

        PlasmaComponents3.ScrollView {
            anchors.fill: parent
            contentWidth: availableWidth

            ColumnLayout {
                width: parent.width
                spacing: Kirigami.Units.smallSpacing

                Repeater {
                    model: root.report ? root.report.sections : []
                    delegate: ColumnLayout {
                        id: sec
                        required property var modelData
                        readonly property var rows: modelData.rows.filter(r => !Plasmoid.configuration.onlyProblems || r.status !== "ok")
                        visible: rows.length > 0
                        Layout.fillWidth: true
                        spacing: 2

                        PlasmaExtras.Heading {
                            level: 5
                            text: sec.modelData.title
                            Layout.topMargin: Kirigami.Units.smallSpacing
                        }
                        Repeater {
                            model: sec.rows
                            delegate: RowLayout {
                                required property var modelData
                                Layout.fillWidth: true
                                Layout.leftMargin: Kirigami.Units.smallSpacing
                                Rectangle {
                                    width: Kirigami.Units.smallSpacing * 2
                                    height: width
                                    radius: width / 2
                                    color: root.stateColor(modelData.status)
                                }
                                PlasmaComponents3.Label {
                                    text: modelData.name
                                    elide: Text.ElideRight
                                    Layout.fillWidth: true
                                    Layout.preferredWidth: 3
                                }
                                PlasmaComponents3.Label {
                                    text: modelData.detail
                                    color: modelData.status === "ok" ? Kirigami.Theme.textColor : root.stateColor(modelData.status)
                                    opacity: modelData.status === "ok" ? 0.7 : 1
                                    elide: Text.ElideRight
                                    horizontalAlignment: Text.AlignRight
                                    Layout.fillWidth: true
                                    Layout.preferredWidth: 2
                                }
                            }
                        }
                    }
                }

                PlasmaExtras.PlaceholderMessage {
                    visible: root.report !== null && Plasmoid.configuration.onlyProblems && root.report.status === "ok"
                    Layout.fillWidth: true
                    iconName: "checkmark"
                    text: "Wszystko OK"
                }
                PlasmaExtras.PlaceholderMessage {
                    visible: root.error !== ""
                    Layout.fillWidth: true
                    iconName: "dialog-error"
                    text: "platform_state nie zadziałał"
                    explanation: root.error
                }
            }
        }
    }
}
