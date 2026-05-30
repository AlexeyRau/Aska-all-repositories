Name:       ru.template.Aska
Summary:    Моё приложения для ОС Аврора
Version:    0.1
Release:    1
License:    BSD-3-Clause
URL:        https://auroraos.ru
Source0:    %{name}-%{version}.tar.bz2

Requires:   sailfishsilica-qt5 >= 0.10.9
BuildRequires:  pkgconfig(auroraapp)
BuildRequires:  pkgconfig(Qt5Core)
BuildRequires:  pkgconfig(Qt5Qml)
BuildRequires:  pkgconfig(Qt5Quick)

%description
Короткое описание моего приложения для ОС Аврора

%prep
%autosetup

%build

%cmake -GNinja
%ninja_build

%install
%ninja_install

mkdir -p %{buildroot}%{_libexecdir}/%{name}/bin
mkdir -p %{buildroot}%{_datadir}/%{name}/models/

install -m 755 %{buildroot}%{_bindir}/llama-cli %{buildroot}%{_libexecdir}/%{name}/bin/llama-cli
chmod -R 755 %{buildroot}%{_libexecdir}/%{name}/bin/*

rm -f %{buildroot}%{_bindir}/llama-*

rm -rf %{buildroot}%{_includedir}/ggml*
rm -rf %{buildroot}%{_includedir}/llama*
rm -rf %{buildroot}%{_includedir}/mtmd*
rm -rf %{buildroot}%{_includedir}/gguf.h

rm -rf %{buildroot}%{_libdir}/libggml*
rm -rf %{buildroot}%{_libdir}/libllama*
rm -rf %{buildroot}%{_libdir}/libmtmd*

rm -rf %{buildroot}%{_libdir}/cmake/
rm -rf %{buildroot}%{_libdir}/pkgconfig/
rm -f %{buildroot}%{_bindir}/convert_hf_to_gguf.py

%files
%defattr(755,root,root,-)
%{_bindir}/%{name}
%{_libexecdir}/%{name}/
%defattr(644,root,root,-)
%{_datadir}/%{name}
%{_datadir}/applications/%{name}.desktop
%{_datadir}/icons/hicolor/*/apps/%{name}.png
