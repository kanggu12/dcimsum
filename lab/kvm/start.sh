#!/bin/sh
# The screen, its picture, and the VNC server in front of it. The picture is a plain field of one
# color, which a test finds in what the browser draws.
set -eu
# Without -noreset the screen starts again, and loses its colour, when its last client leaves.
Xvfb :0 -screen 0 800x600x24 -nolisten tcp -noreset &
# The screen is there once its socket is.
for _ in $(seq 50); do [ -S /tmp/.X11-unix/X0 ] && break; sleep 0.1; done
export DISPLAY=:0
xsetroot -solid '#2f6f9f'
# VNC keeps eight characters of a password, as every VNC server does.
x11vnc -storepasswd "$LAB_VNC_PASSWORD" /tmp/vnc.pass >/dev/null 2>&1
exec x11vnc -display :0 -rfbport 5900 -rfbauth /tmp/vnc.pass -forever -shared -noxdamage -quiet
