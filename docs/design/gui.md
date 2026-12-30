---
status: living
---

# GUI

This file documents the graphical user interface.

## Overview

- `sondactl gui` becomes `gjs`, running `main.js` with the path of the
  [control](control.md) socket.

- `main.js` shows a web page in a GTK window, using WebKitGTK.

- The page loads from `sonda://gui/`. `main.js` serves the page files
  from its own directory, and forwards the requests for `/api/` as HTTP
  over the control socket.

- Thus, the GUI uses no TCP and no additional daemon, and scan does not
  know that the GUI exists.

- The GUI has the access of the user who runs it: the user must be in
  the `_sonda` group (see [systemd](systemd.md)).

## Responses

- `main.js` reads each response completely before passing it to the page,
  so an endpoint that the page uses must send finite responses. The
  journal does: it uses long polling.

## See Also

- [control](control.md)
- [debian](debian.md)
