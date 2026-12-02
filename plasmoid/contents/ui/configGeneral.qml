import QtQuick
import QtQuick.Controls as QQC2
import org.kde.kirigami as Kirigami
import org.kde.kcmutils as KCM

KCM.SimpleKCM {
    property alias cfg_command: command.text
    property alias cfg_configFile: configFile.text
    property alias cfg_interval: interval.value
    property alias cfg_onlyProblems: onlyProblems.checked

    Kirigami.FormLayout {
        QQC2.TextField {
            id: command
            Kirigami.FormData.label: "Program:"
            Layout.minimumWidth: Kirigami.Units.gridUnit * 20
        }
        QQC2.TextField {
            id: configFile
            Kirigami.FormData.label: "Konfiguracja (-c):"
            placeholderText: "domyślna (~/.config/platform-state/config.yml)"
            Layout.minimumWidth: Kirigami.Units.gridUnit * 20
        }
        QQC2.SpinBox {
            id: interval
            Kirigami.FormData.label: "Odświeżanie co (min):"
            from: 1
            to: 1440
        }
        QQC2.CheckBox {
            id: onlyProblems
            Kirigami.FormData.label: "Lista:"
            text: "pokazuj tylko ostrzeżenia i problemy"
        }
    }
}
