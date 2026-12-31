// SPDX-License-Identifier: GPL-3.0-or-later

// Shows the sonda GUI in a GTK window.
//
// usage: gjs -m main.js SOCKET
//
// SOCKET is the path of the `sonda-scand` control socket.
//
// The window loads `sonda://gui/`. We serve the page from the directory
// containing this file, and forward `/api/` as HTTP over SOCKET.

import Gio from 'gi://Gio';
import GLib from 'gi://GLib';
import Gtk from 'gi://Gtk?version=4.0';
import Soup from 'gi://Soup?version=3.0';
import WebKit from 'gi://WebKit?version=6.0';
import System from 'system';

const guiDir = Gio.File.new_for_uri(import.meta.url).get_parent();

// pageFiles maps the URL path of each file we serve to its name and type.
const pageFiles = {
    '/': ['index.html', 'text/html'],
    '/api.js': ['api.js', 'text/javascript'],
    '/app.js': ['app.js', 'text/javascript'],
    '/jobs.js': ['jobs.js', 'text/javascript'],
    '/journal.js': ['journal.js', 'text/javascript'],
    '/journalformat.js': ['journalformat.js', 'text/javascript'],
    '/journalreader.js': ['journalreader.js', 'text/javascript'],
    '/style.css': ['style.css', 'text/css'],
    '/table.js': ['table.js', 'text/javascript'],
    '/time.js': ['time.js', 'text/javascript'],
    '/workflows.js': ['workflows.js', 'text/javascript'],
};

// respond finishes request with the given status, content type, and bytes.
function respond(request, status, contentType, bytes) {
    const response = WebKit.URISchemeResponse.new(
        Gio.MemoryInputStream.new_from_bytes(bytes), bytes.get_size());
    response.set_status(status, null);
    response.set_content_type(contentType);
    request.finish_with_response(response);
}

// respondText finishes request with the given status and text.
function respondText(request, status, text) {
    respond(request, status, 'text/plain', new GLib.Bytes(new TextEncoder().encode(text)));
}

// serveFile finishes request with the page file at path.
function serveFile(request, path) {
    if (!Object.hasOwn(pageFiles, path)) {
        respondText(request, 404, `not found: ${path}`);
        return;
    }
    const [name, contentType] = pageFiles[path];
    try {
        const [bytes] = guiDir.get_child(name).load_bytes(null);
        respond(request, 200, contentType, bytes);
    } catch (err) {
        respondText(request, 500, err.message);
    }
}

// forward sends request to `sonda-scand` and finishes it with the response.
function forward(session, request, uri) {
    // 1. Map `sonda://gui/PATH?QUERY` to `http://sonda/PATH?QUERY`.
    const query = uri.get_query();
    const target = `http://sonda${uri.get_path()}${query ? `?${query}` : ''}`;
    const msg = Soup.Message.new(request.get_http_method(), target);
    const body = request.get_http_body();
    if (body) {
        msg.set_request_body('application/json', body, -1);
    }

    // 2. Read the whole response before answering. If we pass the Soup
    // stream to WebKit, nobody closes it, and its connection stays busy.
    session.send_and_read_async(msg, GLib.PRIORITY_DEFAULT, null, (_, result) => {
        try {
            const bytes = session.send_and_read_finish(result);
            const contentType = msg.get_response_headers().get_content_type()[0];
            respond(request, msg.get_status(), contentType ?? 'application/octet-stream', bytes);
        } catch (err) {
            respondText(request, 502, `cannot talk to sonda-scand: ${err.message}`);
        }
    });
}

// main shows the window and returns the exit code.
function main() {
    // 1. Parse the command line.
    if (ARGV.length !== 1) {
        printerr('usage: gjs -m main.js SOCKET');
        return 2;
    }
    const session = new Soup.Session({
        max_conns_per_host: 10, // the default, 2, is too low with long polling
        remote_connectable: Gio.UnixSocketAddress.new(ARGV[0]),
        timeout: 10, // seconds; must be longer than the journal long poll
    });

    // 2. Handle the `sonda://` scheme. Being secure and CORS enabled
    // allows the page to use `fetch` and ES modules.
    const context = WebKit.WebContext.get_default();
    const security = context.get_security_manager();
    security.register_uri_scheme_as_secure('sonda');
    security.register_uri_scheme_as_cors_enabled('sonda');
    context.register_uri_scheme('sonda', (request) => {
        const uri = GLib.Uri.parse(request.get_uri(), GLib.UriFlags.ENCODED);
        const path = uri.get_path();
        if (path.startsWith('/api/')) {
            forward(session, request, uri);
        } else {
            serveFile(request, path);
        }
    });

    // 3. Show the window.
    const app = new Gtk.Application({application_id: 'io.github.bassosimone.sonda'});
    app.connect('activate', () => {
        // Activating again (e.g., running the GUI twice) shows the same window.
        if (app.active_window) {
            app.active_window.present();
            return;
        }
        const webView = new WebKit.WebView();
        webView.get_settings().enable_developer_extras = true;
        const window = new Gtk.ApplicationWindow({
            application: app,
            child: webView,
            default_height: 700,
            default_width: 1000,
            title: 'sonda',
        });
        webView.load_uri('sonda://gui/');
        window.present();
    });
    return app.run([System.programInvocationName]);
}

System.exit(main());
