#ifndef BACKENDPROCESS_H
#define BACKENDPROCESS_H

#include <QObject>
#include <QProcess>
#include <QJsonObject>

class BackendProcess : public QObject
{
    Q_OBJECT
    Q_PROPERTY(QString status READ status NOTIFY statusChanged)
    Q_PROPERTY(bool ready READ isReady NOTIFY statusChanged)
    Q_PROPERTY(bool busy READ isBusy NOTIFY statusChanged)
    Q_PROPERTY(QString lastError READ lastError NOTIFY errorOccurred)

public:
    explicit BackendProcess(QObject *parent = nullptr);
    ~BackendProcess() override;

    QString status() const;
    bool isReady() const;
    bool isBusy() const;
    QString lastError() const;

    Q_INVOKABLE void start();
    Q_INVOKABLE void stop();
    Q_INVOKABLE void summarize(const QString &query);
    Q_INVOKABLE void cancel();

signals:
    void statusChanged();
    void errorOccurred(const QString &message);
    void summarizeResult(const QString &query,
                         const QVariantList &results,
                         const QString &description);
    void backendReady();
    void backendStopped();
    void summarizeChunk(const QString &query, const QString &chunk);
    void summarizeDone(const QString &query, const QVariantList &results);
    void backendStatusUpdate(const QString &message);

private slots:
    void onReadyRead();
    void onProcessFinished(int exitCode, QProcess::ExitStatus exitStatus);
    void onProcessError(QProcess::ProcessError error);

private:
    void sendCommand(const QJsonObject &cmd);
    void handleMessage(const QJsonObject &msg);
    void setStatus(const QString &newStatus);
    void setLastError(const QString &err);

    QProcess *m_process;
    QString m_status; // "stopped", "starting", "ready", "busy"
    QString m_lastError;
    QByteArray m_buffer;
};

#endif // BACKENDPROCESS_H
