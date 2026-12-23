import json
import os
import sys
from urllib.parse import urlsplit

import gi
gi.require_version("Gtk", "3.0")
gi.require_version("WebKit2", "4.1")
from gi.repository import GLib, Gtk, WebKit2

url = sys.argv[1]
GLib.set_prgname("sparkx")

manager = WebKit2.UserContentManager()
view = WebKit2.WebView.new_with_user_content_manager(manager)
pick_folder = False


def on_message(manager, result):
    global pick_folder
    pick_folder = True


manager.register_script_message_handler("sparkxFolder")
manager.connect("script-message-received::sparkxFolder", on_message)


def on_file_chooser(view, request):
    # WebKitGTK ignores <input webkitdirectory>, so choose the folder here.
    global pick_folder
    if not pick_folder:
        return False
    pick_folder = False
    dialog = Gtk.FileChooserNative.new("Choose a folder", window, Gtk.FileChooserAction.SELECT_FOLDER, None, None)
    files, names = [], []
    if dialog.run() == Gtk.ResponseType.ACCEPT:
        root = dialog.get_filename()
        for base, _, entries in os.walk(root):
            for entry in sorted(entries):
                path = os.path.join(base, entry)
                if os.path.isfile(path):
                    files.append(path)
                    names.append(os.path.relpath(path, os.path.dirname(root)))
    if not files:
        request.cancel()
        return True
    view.run_javascript("window.sparkxFolderPaths = %s;" % json.dumps(names), None, None, None)
    request.select_files(files)
    return True


view.connect("run-file-chooser", on_file_chooser)


def on_tls_error(view, failing_uri, certificate, errors):
    # SparkX uses a self-signed certificate; trust it for this machine only.
    host = urlsplit(failing_uri).hostname
    if host != "127.0.0.1":
        return False
    view.get_context().allow_tls_certificate_for_host(certificate, host)
    view.load_uri(failing_uri)
    return True


view.connect("load-failed-with-tls-errors", on_tls_error)
# Give the server a moment if it is still starting.
view.connect("load-failed", lambda v, event, uri, error: GLib.timeout_add(300, lambda: v.load_uri(uri) and False) or True)

header = Gtk.HeaderBar(title="SparkX", show_close_button=True)
header.set_decoration_layout(":minimize,maximize,close")

window = Gtk.Window()
window.set_titlebar(header)
window.set_default_size(1000, 700)
window.set_icon_name("sparkx")
window.add(view)
window.connect("destroy", Gtk.main_quit)
window.show_all()
view.load_uri(url)
Gtk.main()
