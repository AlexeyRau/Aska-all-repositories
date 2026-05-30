#include "backendprocess.h"
#include <QJsonDocument>
#include <QJsonArray>
#include <QStandardPaths>
#include <QDir>
#include <QDebug>

BackendProcess::BackendProcess(QObject *parent)
    : QObject(parent), m_process(nullptr), m_status("stopped")
{
}

BackendProcess::~BackendProcess()
{
    stop();
}

QString BackendProcess::status() const { return m_status; }
bool BackendProcess::isReady() const { return m_status == "ready"; }
bool BackendProcess::isBusy() const { return m_status == "busy"; }
QString BackendProcess::lastError() const { return m_lastError; }

void BackendProcess::setStatus(const QString &newStatus)
{
    if (m_status != newStatus)
    {
        m_status = newStatus;
        emit statusChanged();
    }
}

void BackendProcess::setLastError(const QString &err)
{
    m_lastError = err;
    emit errorOccurred(err);
}

void BackendProcess::start()
{
    if (m_process)
    {
        qWarning() << "BackendProcess: already running";
        return;
    }

    m_process = new QProcess(this);
    m_buffer.clear();

    connect(m_process, &QProcess::readyReadStandardOutput,
            this, &BackendProcess::onReadyRead);
    connect(m_process, static_cast<void (QProcess::*)(int, QProcess::ExitStatus)>(&QProcess::finished),
            this, &BackendProcess::onProcessFinished);
    connect(m_process, &QProcess::errorOccurred,
            this, &BackendProcess::onProcessError);

    m_process->setProcessChannelMode(QProcess::ForwardedErrorChannel);

    QString binary = QStringLiteral("/usr/libexec/ru.template.Aska/bin/aska-backend");

    QString dataDir = QStandardPaths::writableLocation(QStandardPaths::GenericDataLocation);
    QString modelPath = dataDir + QStringLiteral("/ru.template/Aska/models/"
                                                 "qwen2.5-1.5b-instruct-q4_k_m.gguf");

    QStringList args;
    args << "--embedding-url" << "https://stylishly-original-hawk.cloudpub.ru/embed"
         << "--qdrant-url" << "https://charmingly-durable-ox.cloudpub.ru"
         << "--collection" << "law_work"
         << "--model" << modelPath
         << "--threads" << "6"
         << "--llama-bin" << "/usr/libexec/ru.template.Aska/bin/llama-cli"
         << "--min-score" << "0.8"
         << "--debug";

    qDebug() << "BackendProcess: starting" << binary << args;

    setStatus("starting");
    m_process->start(binary, args);

    if (!m_process->waitForStarted(5000))
    {
        setLastError("Failed to start backend process: " + m_process->errorString());
        setStatus("stopped");
        m_process->deleteLater();
        m_process = nullptr;
    }
}

void BackendProcess::stop()
{
    if (!m_process)
        return;

    if (m_process->state() == QProcess::Running)
    {
        QJsonObject cmd;
        cmd["command"] = "exit";
        sendCommand(cmd);

        if (!m_process->waitForFinished(5000))
        {
            qWarning() << "BackendProcess: force killing";
            m_process->kill();
            m_process->waitForFinished(3000);
        }
    }

    m_process->deleteLater();
    m_process = nullptr;
    m_buffer.clear();
    setStatus("stopped");
    emit backendStopped();
}

void BackendProcess::cancel()
{
    if (!isBusy())
    {
        return;
    }

    QJsonObject cmd;
    cmd["command"] = "cancel";
    sendCommand(cmd);
}

void BackendProcess::summarize(const QString &query)
{
    if (!isReady())
    {
        setLastError("Backend is not ready (status: " + m_status + ")");
        return;
    }

    QJsonObject cmd;
    cmd["command"] = "summarize";
    cmd["query"] = query;

    setStatus("busy");
    sendCommand(cmd);
}

void BackendProcess::sendCommand(const QJsonObject &cmd)
{
    if (!m_process || m_process->state() != QProcess::Running)
    {
        setLastError("Backend process is not running");
        return;
    }

    QByteArray data = QJsonDocument(cmd).toJson(QJsonDocument::Compact) + '\n';

    QJsonDocument logDoc = QJsonDocument::fromJson(data.trimmed());
    QString query = logDoc.object()["query"].toString();
    qDebug() << "BackendProcess: >>>"
             << logDoc.object()["command"].toString()
             << (query.isEmpty() ? "" : "| query: " + query);

    m_process->write(data);
}

void BackendProcess::onReadyRead()
{
    m_buffer += m_process->readAllStandardOutput();

    while (true)
    {
        int idx = m_buffer.indexOf('\n');
        if (idx < 0)
            break;

        QByteArray line = m_buffer.left(idx).trimmed();
        m_buffer = m_buffer.mid(idx + 1);

        if (line.isEmpty())
            continue;

        QJsonDocument logDoc = QJsonDocument::fromJson(line);
        if (!logDoc.isNull())
        {
            QJsonObject obj = logDoc.object();
            QString status = obj["status"].toString();
            QString msg = obj["message"].toString();
            QString cmd = obj["command"].toString();
            if (!msg.isEmpty())
                qDebug() << "BackendProcess: [" << status << "]" << msg;
            else
                qDebug() << "BackendProcess: [" << status << "]" << cmd;
        }

        QJsonParseError parseError;
        QJsonDocument doc = QJsonDocument::fromJson(line, &parseError);
        if (parseError.error != QJsonParseError::NoError)
        {
            qWarning() << "BackendProcess: JSON parse error:" << parseError.errorString();
            continue;
        }

        handleMessage(doc.object());
    }
}

void BackendProcess::handleMessage(const QJsonObject &msg)
{
    QString msgStatus = msg["status"].toString();

    if (msgStatus == "ready")
    {
        setStatus("ready");
        emit backendReady();
        return;
    }

    // error
    if (msgStatus == "error")
    {
        QString errorMsg = msg["message"].toString("Unknown backend error");
        setLastError(errorMsg);
        setStatus("ready");
        return;
    }

    // ok
    if (msgStatus == "ok")
    {
        QString command = msg["command"].toString();

        if (command == "summarize")
        {
            QJsonObject data = msg["data"].toObject();
            QString query = data["query"].toString();
            QString description = data["description"].toString();

            QVariantList results;
            QJsonArray arr = data["results"].toArray();
            for (const QJsonValue &val : arr)
            {
                QJsonObject item = val.toObject();
                QVariantMap result;
                result["id"] = item["id"].toInt();
                result["score"] = item["score"].toDouble();

                QJsonObject payload = item["payload"].toObject();
                QVariantMap payloadMap;
                for (auto it = payload.begin(); it != payload.end(); ++it)
                {
                    payloadMap[it.key()] = it.value().toVariant();
                }
                result["payload"] = payloadMap;
                results.append(result);
            }

            setStatus("ready");
            emit summarizeResult(query, results, description);
        }
        else if (command == "cancel")
        {
            setStatus("ready");
        }
        else if (command == "exit")
        {
        }
        else if (command == "search")
        {
            setStatus("ready");
        }

        return;
    }

    if (msgStatus == "chunk")
    {
        QJsonObject data = msg["data"].toObject();
        emit summarizeChunk(
            data["query"].toString(),
            data["chunk"].toString());
        return;
    }

    if (msgStatus == "done")
    {
        QJsonObject data = msg["data"].toObject();
        QVariantList results;
        QJsonArray arr = data["results"].toArray();
        for (const QJsonValue &val : arr)
        {
            QJsonObject item = val.toObject();
            QVariantMap result;
            result["id"] = item["id"].toInt();
            result["score"] = item["score"].toDouble();

            QJsonObject payload = item["payload"].toObject();
            QVariantMap payloadMap;
            for (auto it = payload.begin(); it != payload.end(); ++it)
            {
                payloadMap[it.key()] = it.value().toVariant();
            }
            result["payload"] = payloadMap;
            results.append(result);
        }
        setStatus("ready");
        emit summarizeDone(data["query"].toString(), results);
        return;
    }

    if (msgStatus == "status")
    {
        emit backendStatusUpdate(msg["message"].toString());
        return;
    }

    qWarning() << "BackendProcess: unknown status:" << msgStatus;
}

void BackendProcess::onProcessFinished(int exitCode, QProcess::ExitStatus exitStatus)
{
    qDebug() << "BackendProcess: finished, code=" << exitCode
             << "exitStatus=" << exitStatus;

    if (exitStatus == QProcess::CrashExit)
    {
        setLastError("Backend process crashed");
    }
    else if (exitCode != 0)
    {
        setLastError("Backend exited with code " + QString::number(exitCode));
    }

    m_process->deleteLater();
    m_process = nullptr;
    m_buffer.clear();
    setStatus("stopped");
    emit backendStopped();
}

void BackendProcess::onProcessError(QProcess::ProcessError error)
{
    Q_UNUSED(error)
    if (m_process)
    {
        setLastError("Process error: " + m_process->errorString());
    }
}
