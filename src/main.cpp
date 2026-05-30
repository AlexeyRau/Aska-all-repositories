#include <QtQuick>
#include <auroraapp.h>
#include "backendprocess.h"

int main(int argc, char *argv[])
{
    qmlRegisterType<BackendProcess>("ru.template.Aska", 1, 0, "BackendProcess");

    QScopedPointer<QGuiApplication> application(Aurora::Application::application(argc, argv));
    application->setOrganizationName(QStringLiteral("ru.template"));
    application->setApplicationName(QStringLiteral("Aska"));

    QScopedPointer<QQuickView> view(Aurora::Application::createView());
    view->setSource(Aurora::Application::pathTo(QStringLiteral("qml/Aska.qml")));
    view->show();

    return application->exec();
}
