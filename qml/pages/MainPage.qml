import QtQuick 2.0
import Sailfish.Silica 1.0
import ru.template.Aska 1.0

Page {
    id: root
    objectName: "mainPage"
    allowedOrientations: Orientation.Portrait

    readonly property real screenScale: Screen.width / 412
    property real requestStartTime: 0
    property bool isWaiting: false
    property int streamingMessageIndex: -1

    BackendProcess {
        id: backend

        onBackendReady: {
            console.log("Backend ready")
        }

        onBackendStopped: {
            console.log("Backend stopped")
            if (root.isWaiting) {
                root.isWaiting = false;
                chatModel.append({
                                     "message": "Ошибка: бэкенд остановился.",
                                     "isUser": false
                                 });
            }
        }
        
        onBackendStatusUpdate: {
            if (root.streamingMessageIndex === -1) {
                chatModel.append({ "message": message, "isUser": false })
                root.streamingMessageIndex = chatModel.count - 1
            } else {
                chatModel.setProperty(root.streamingMessageIndex, "message", message)
            }
        }

        onSummarizeChunk: {
            if (root.streamingMessageIndex === -1) {
                chatModel.append({ "message": chunk, "isUser": false })
                root.streamingMessageIndex = chatModel.count - 1
            } else {
                var current = chatModel.get(root.streamingMessageIndex).message
                var isStillStatus = (current === "Векторизация запроса..."
                                     || current === "Поиск по базе..."
                                     || current === "Генерация ответа...")
                if (isStillStatus) {
                    chatModel.setProperty(root.streamingMessageIndex, "message", chunk.trim())
                } else {
                    chatModel.setProperty(root.streamingMessageIndex, "message", current + chunk)
                }
            }
        }

        onSummarizeDone: {
            root.isWaiting = false
            root.streamingMessageIndex = -1
        }

        onErrorOccurred: {
            root.isWaiting = false
            root.streamingMessageIndex = -1
            chatModel.append({ "message": "Ошибка: " + message, "isUser": false })
        }
    }

    Component.onCompleted: {
        backend.start()
    }

    Component.onDestruction: {
        backend.stop()
    }

    ListModel {
        id: chatModel
    }

    function sendMessage() {
        var msg = textEdit.text.trim();
        if (msg.length > 0 && !isWaiting) {
            if (!backend.ready) {
                chatModel.append({
                                     "message": "Бэкенд ещё не готов, подождите...",
                                     "isUser": false
                                 });
                return;
            }

            isWaiting = true;
            chatModel.append({"message": msg, "isUser": true});

            textEdit.text = "";
            textEdit.focus = false;
            requestStartTime = Date.now();

            backend.summarize(msg);
        }
    }

    Rectangle {
        anchors.fill: parent
        color: "#FFFFFF"
        z: -1
    }
    MouseArea {
        anchors.fill: parent
        z: 0
        onClicked: {
            console.log("Клик в MouseArea")
            if (textEdit.activeFocus) {
                console.log("Клик в MouseArea во время textEdit")
                textEdit.focus = false;
            }
        }
    }
    Image {
        id: trashButton
        source: Qt.resolvedUrl("../../images/icon_delete.png")
        width: 48 * root.screenScale; height: 48 * root.screenScale
        anchors {
            top: parent.top; topMargin: 8 * root.screenScale
            left: parent.left; leftMargin: 23 * root.screenScale
        }
        z: 10
        MouseArea {
            anchors.fill: parent
            onClicked: {
                backend.cancel()
                chatModel.clear()
                root.streamingMessageIndex = -1
                root.isWaiting = false
            }
        }
    }

    Image {
        id: logo
        source: Qt.resolvedUrl("../../images/logo.png")
        width: 366 * root.screenScale; height: 140 * root.screenScale
        fillMode: Image.PreserveAspectFit
        anchors {
            top: trashButton.bottom; topMargin: 100 * root.screenScale
            horizontalCenter: parent.horizontalCenter
        }

        opacity: chatModel.count === 0 ? 1.0 : 0.0
        Behavior on opacity { NumberAnimation { duration: 400 } }
    }

    Column {
        id: loadingIndicator
        anchors {
            top: logo.bottom; topMargin: 24 * root.screenScale
            horizontalCenter: parent.horizontalCenter
        }
        spacing: 12 * root.screenScale
        opacity: (backend.status === "starting" || backend.status === "stopped") && chatModel.count === 0 ? 1.0 : 0.0
        Behavior on opacity { NumberAnimation { duration: 400 } }

        BusyIndicator {
            anchors.horizontalCenter: parent.horizontalCenter
            running: loadingIndicator.opacity > 0
            size: BusyIndicatorSize.Medium
        }

        Text {
            anchors.horizontalCenter: parent.horizontalCenter
            text: backend.status === "starting" ? "Загрузка модели..." : "Запуск..."
            color: "#B3B3B3"
            font.pixelSize: 14 * root.screenScale
        }
    }

    SilicaListView {
        id: chatView
        width: parent.width

        height: 632 * root.screenScale
        anchors {
            top: trashButton.bottom
            topMargin: 5 * root.screenScale
        }
        model: chatModel
        clip: true
        spacing: 18 * root.screenScale

        onCountChanged: scrollTimer.start()
        Timer { id: scrollTimer; interval: 50; onTriggered: chatView.scrollToBottom() }

        delegate: Item {
            width: chatView.width
            height: bubble.height

            Rectangle {
                id: bubble

                width: Math.max(100 * root.screenScale, Math.min(parent.width * 0.8, messageText.implicitWidth + 32 * root.screenScale))
                height: messageText.implicitHeight + 32 * root.screenScale
                radius: 12 * root.screenScale
                border.color: "#CAC4D0"
                border.width: 1

                color: model.isUser ? "#EADDFF" : "#FFD8E4"
                anchors.right: model.isUser ? parent.right : undefined
                anchors.left: model.isUser ? undefined : parent.left
                anchors.rightMargin: 13 * root.screenScale
                anchors.leftMargin: 13 * root.screenScale

                Text {
                    id: messageText
                    text: model.message
                    width: parent.width - 32 * root.screenScale
                    anchors.centerIn: parent
                    font.pixelSize: 16 * root.screenScale
                    color: "black"
                    wrapMode: Text.Wrap
                }
            }
        }

        header: Item { width: 1; height: 18 * root.screenScale }
        footer: Item { width: 1; height: 18 * root.screenScale }
    }

    Rectangle {
        id: inputBlock
        width: 386 * root.screenScale
        height: textContainer.height + buttonsRow.height + (48 * root.screenScale)
        anchors {
            horizontalCenter: parent.horizontalCenter
            bottom: parent.bottom
            bottomMargin: 33 * root.screenScale
        }
        color: "#FFFFFF"; border.color: "#CAC4D0"; border.width: 1; radius: 12 * root.screenScale

        SilicaFlickable {
            id: textContainer
            width: 354 * root.screenScale
            height: Math.max(22 * root.screenScale, Math.min(textEdit.contentHeight, 110 * root.screenScale))
            anchors { top: parent.top; topMargin: 16 * root.screenScale; horizontalCenter: parent.horizontalCenter }
            contentHeight: textEdit.height
            clip: true
            interactive: true

            TextEdit {
                id: textEdit
                enabled: !isWaiting
                opacity: isWaiting ? 0.5 : 1.0
                width: parent.width
                height: Math.max(textContainer.height, contentHeight)
                font.pixelSize: 16 * root.screenScale
                color: "black"
                wrapMode: TextEdit.Wrap
                onCursorRectangleChanged: {
                    if (cursorRectangle.y + cursorRectangle.height > textContainer.contentY + textContainer.height) {
                        textContainer.contentY = cursorRectangle.y + cursorRectangle.height - textContainer.height
                    } else if (cursorRectangle.y < textContainer.contentY) {
                        textContainer.contentY = cursorRectangle.y
                    }
                }
                Text {
                    text: "What would you like to know?"
                    color: "#B3B3B3"; font.pixelSize: 16 * root.screenScale
                    visible: textEdit.text.length === 0
                }
            }
        }

        Item {
            id: buttonsRow
            width: 354 * root.screenScale; height: 36 * root.screenScale
            anchors { bottom: parent.bottom; bottomMargin: 16 * root.screenScale; horizontalCenter: parent.horizontalCenter }

            Image { //Было решено отказаться от этой функции, вместо значка войса поставил картинку-заглушку
                source: Qt.resolvedUrl("../../images/icon_voice.png")
                width: 36 * root.screenScale; height: 36 * root.screenScale
                enabled: !isWaiting
                opacity: isWaiting ? 0.3 : 1.0
                anchors.left: parent.left
                MouseArea { anchors.fill: parent; onClicked: console.log("Голос") }
            }

            Image {
                source: Qt.resolvedUrl("../../images/icon_send.png")
                width: 36 * root.screenScale; height: 36 * root.screenScale
                opacity: (textEdit.text.length > 0 && !isWaiting) ? 1.0 : 0.3
                enabled: !isWaiting && textEdit.text.length > 0
                anchors.right: parent.right
                MouseArea {
                    anchors.fill: parent
                    onClicked: root.sendMessage()
                }
            }
        }
    }
}
