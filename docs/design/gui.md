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

## Page

The page uses plain JavaScript modules: no framework, no dependencies,
and no build step. To keep it tidy:

- `api.js` is the only module that knows the API of scan.

- Each section of the page has its own module (e.g., `workflows.js`),
  which only changes the elements of that section, and does not import
  other sections.

- `app.js` connects them: it requests the data, passes it to the
  sections, and handles the actions of the user. The exception is
  `journal.js`, which requests its own data, because it follows one
  source at a time, using long polling.

- Scan has the state. After an action, `app.js` requests the data again,
  rather than guessing what changed.

- Every request may fail, e.g., because scan is restarting. The functions
  in `api.js` throw on failure, and `app.js` catches: the page shows the
  error, keeps the old data, and tries again at the next refresh.

- Text enters the page through `textContent` or `append`, never `innerHTML`: the
  events may contain text that comes from the internet, and the page can
  change the workflows.

- `journalformat.js` is a port of the Go code behind `sondactl journal -o
  short`: change them together. Scan does not format the events, because the
  journal resumes at any byte, and the format depends on earlier events.

- `main.js` lists the files that it serves: add new files there.

## Responses

- `main.js` reads each response completely before passing it to the page,
  so an endpoint that the page uses must send finite responses. The
  journal does: it uses long polling.

## See Also

- [control](control.md)
- [debian](debian.md)
