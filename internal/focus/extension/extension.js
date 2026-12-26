import Gio from "gi://Gio";
import GLib from "gi://GLib";
import Shell from "gi://Shell";

import { Extension } from "resource:///org/gnome/shell/extensions/extension.js";

const API = `<node>
  <interface name="io.github.haikelz.ncm.Focus">
    <property name="App" type="s" access="read"/>
    <property name="Running" type="a(ss)" access="read"/>
  </interface>
</node>`;

// An app without a menu entry has a temporary ID, so its window class names it.
const id = (app) =>
  (app.is_window_backed() ? app.get_windows()[0]?.get_wm_class() : app.get_id().replace(/\.desktop$/, "")) ??
  "";

export default class NCMFocus extends Extension {
  enable() {
    this._tracker = Shell.WindowTracker.get_default();
    this._api = Gio.DBusExportedObject.wrapJSObject(API, this);
    this._api.export(Gio.DBus.session, "/io/github/haikelz/ncm/Focus");
    this._changed = this._tracker.connect("notify::focus-app", () =>
      this._api.emit_property_changed("App", new GLib.Variant("s", this.App)),
    );
  }

  disable() {
    this._tracker.disconnect(this._changed);
    this._api.unexport();
    this._tracker = this._api = this._changed = null;
  }

  get App() {
    const app = this._tracker.focus_app;
    return app ? id(app) : "";
  }

  get Running() {
    return Shell.AppSystem.get_default()
      .get_running()
      .map((app) => [id(app), app.get_name()]);
  }
}
