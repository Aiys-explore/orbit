# WebView2 loader

`WebView2Loader.dll` (x64) is Microsoft's official WebView2 SDK native loader
(taken from `runtimes/win-x64/native/WebView2Loader.dll` in the WebView2 SDK).
It is embedded into `orbit.exe` and extracted to the Orbit data directory at
first use so Orbit remains a single executable. The loader discovers the
installed Microsoft Edge WebView2 Evergreen Runtime.
