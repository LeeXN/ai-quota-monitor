import base64
import json
import signal
import subprocess
import sys
import threading
from urllib.parse import quote, urlparse

import gi

gi.require_version("Gtk", "3.0")
gi.require_version("Gdk", "3.0")
gi.require_version("Gio", "2.0")
gi.require_version("Pango", "1.0")
from gi.repository import Gdk, Gio, GLib, Gtk, Pango  # noqa: E402

WebKit2 = None
for _wk_ver in ("4.1", "4.0"):
    try:
        gi.require_version("WebKit2", _wk_ver)
        from gi.repository import WebKit2 as _WebKit2

        WebKit2 = _WebKit2
        break
    except Exception:
        pass

AppIndicator = None
for _ai_ns in ("AyatanaAppIndicator3", "AppIndicator3"):
    try:
        gi.require_version(_ai_ns, "0.1")
        AppIndicator = getattr(__import__("gi.repository." + _ai_ns, fromlist=[_ai_ns]), _ai_ns)
        break
    except Exception:
        pass


W_WIDGET = 336
MAX_WIDGET_HEIGHT = 620

COMPACT_LABELS = (
    ("CLAUDE AND GPT MODELS", "Claude/GPT"),
    ("Claude and GPT Models", "Claude/GPT"),
    ("GEMINI MODELS", "Gemini"),
    ("Gemini Models", "Gemini"),
    ("每周额度 (7d)", "每周"),
    ("每周额度", "每周"),
    ("5 小时额度", "5 小时"),
    ("会话窗口 (5h)", "5 小时"),
    (" (5h 刷新)", " · 5h"),
)

SHORT_NAMES = {
    "Google Gemini 桌面版": "Gemini",
    "Google Gemini Desktop": "Gemini",
    "Google Antigravity": "Antigravity",
    "OpenAI GPT Codex": "Codex",
    "Anthropic Claude Code": "Claude Code",
}


def compact_label(text):
    for old, new in COMPACT_LABELS:
        text = text.replace(old, new)
    return text


def clamp_pct(v):
    if v < 0:
        return 0.0
    if v > 100:
        return 100.0
    return float(v)


def emit(payload):
    try:
        sys.stdout.write(json.dumps(payload, ensure_ascii=False) + "\n")
        sys.stdout.flush()
    except Exception:
        pass


def build_css(light, opacity_pct):
    alpha = max(0.40, min(1.0, opacity_pct / 100.0))
    if light:
        bg = f"rgba(245, 245, 242, {alpha:.2f})"
        border = "rgba(190, 194, 187, 0.95)"
        text = "#1d1f1e"
        secondary = "#4d514d"
        divider = "#cccfc9"
        track = "#d2d6cf"
        meter = "#576d66"
        low = "#905216"
        empty = "#a33731"
        hover = "rgba(0, 0, 0, 0.07)"
    else:
        bg = f"rgba(32, 34, 33, {alpha:.2f})"
        border = "rgba(78, 83, 78, 0.95)"
        text = "#f8f9f6"
        secondary = "#c5c9c2"
        divider = "#414541"
        track = "#4d524d"
        meter = "#a5beb2"
        low = "#f6c47c"
        empty = "#ff9d91"
        hover = "rgba(255, 255, 255, 0.10)"

    return f"""
    window.quota-root {{
        background-color: transparent;
    }}
    .quota-shell {{
        background-color: {bg};
        border: 1px solid {border};
        border-radius: 12px;
        color: {text};
        padding: 0;
    }}
    .quota-header {{
        padding: 6px 8px 5px 12px;
        border-bottom: 1px solid {divider};
    }}
    .quota-title {{
        color: {text};
        font-weight: 700;
        font-size: 13px;
    }}
    .quota-stamp {{
        color: {secondary};
        font-size: 11px;
    }}
    .quota-bar-icon {{
        background-color: {meter};
        border-radius: 1px;
    }}
    button.quota-action {{
        background: transparent;
        border: none;
        box-shadow: none;
        color: {secondary};
        font-size: 14px;
        min-width: 24px;
        min-height: 24px;
        padding: 0 3px;
        border-radius: 6px;
    }}
    button.quota-action:hover {{
        background-color: {hover};
        color: {text};
    }}
    .quota-scroll {{
        background-color: transparent;
    }}
    .quota-list {{
        padding: 4px 12px 8px 12px;
    }}
    .quota-card {{
        padding: 6px 0 6px 0;
        border-bottom: 1px solid {divider};
    }}
    .quota-card-last {{
        padding: 6px 0 2px 0;
    }}
    .quota-provider {{
        color: {text};
        font-weight: 700;
        font-size: 12.5px;
    }}
    .quota-account {{
        color: {secondary};
        font-size: 11px;
    }}
    button.quota-account-btn {{
        background: transparent;
        border: none;
        box-shadow: none;
        color: {secondary};
        font-size: 11px;
        padding: 0 2px;
        min-height: 0;
        min-width: 0;
        border-radius: 4px;
    }}
    button.quota-account-btn:hover {{
        background-color: {hover};
        color: {text};
    }}
    .quota-label {{
        color: {secondary};
        font-size: 11.5px;
    }}
    .quota-reset {{
        color: {secondary};
        font-size: 10px;
    }}
    .quota-value {{
        color: {text};
        font-weight: 700;
        font-size: 12px;
    }}
    .quota-value-low {{
        color: {low};
        font-weight: 700;
        font-size: 12px;
    }}
    .quota-value-empty {{
        color: {empty};
        font-weight: 700;
        font-size: 12px;
    }}
    .quota-msg {{
        color: {secondary};
        font-size: 11.5px;
    }}
    progressbar.quota-bar trough {{
        min-width: 76px;
        min-height: 4px;
        background-color: {track};
        border: none;
        border-radius: 2px;
    }}
    progressbar.quota-bar progress {{
        min-height: 4px;
        background-color: {meter};
        border: none;
        border-radius: 2px;
    }}
    progressbar.quota-bar-low trough {{
        min-width: 76px;
        min-height: 4px;
        background-color: {track};
        border: none;
        border-radius: 2px;
    }}
    progressbar.quota-bar-low progress {{
        min-height: 4px;
        background-color: {low};
        border: none;
        border-radius: 2px;
    }}
    progressbar.quota-bar-empty trough {{
        min-width: 76px;
        min-height: 4px;
        background-color: {track};
        border: none;
        border-radius: 2px;
    }}
    progressbar.quota-bar-empty progress {{
        min-height: 4px;
        background-color: {empty};
        border: none;
        border-radius: 2px;
    }}
    """


SNI_XML = """
<node>
  <interface name="org.kde.StatusNotifierItem">
    <property name="Category" type="s" access="read"/>
    <property name="Id" type="s" access="read"/>
    <property name="Title" type="s" access="read"/>
    <property name="Status" type="s" access="read"/>
    <property name="WindowId" type="u" access="read"/>
    <property name="IconName" type="s" access="read"/>
    <property name="IconThemePath" type="s" access="read"/>
    <property name="IconPixmap" type="a(iiay)" access="read"/>
    <property name="OverlayIconName" type="s" access="read"/>
    <property name="OverlayIconPixmap" type="a(iiay)" access="read"/>
    <property name="AttentionIconName" type="s" access="read"/>
    <property name="AttentionIconPixmap" type="a(iiay)" access="read"/>
    <property name="AttentionMovieName" type="s" access="read"/>
    <property name="ToolTip" type="(sa(iiay)ss)" access="read"/>
    <property name="ItemIsMenu" type="b" access="read"/>
    <property name="Menu" type="o" access="read"/>
    <method name="ContextMenu">
      <arg name="x" type="i" direction="in"/>
      <arg name="y" type="i" direction="in"/>
    </method>
    <method name="Activate">
      <arg name="x" type="i" direction="in"/>
      <arg name="y" type="i" direction="in"/>
    </method>
    <method name="SecondaryActivate">
      <arg name="x" type="i" direction="in"/>
      <arg name="y" type="i" direction="in"/>
    </method>
    <method name="Scroll">
      <arg name="delta" type="i" direction="in"/>
      <arg name="orientation" type="s" direction="in"/>
    </method>
    <signal name="NewTitle"/>
    <signal name="NewIcon"/>
    <signal name="NewAttentionIcon"/>
    <signal name="NewOverlayIcon"/>
    <signal name="NewToolTip"/>
    <signal name="NewStatus">
      <arg name="status" type="s"/>
    </signal>
  </interface>
</node>
"""

DBUSMENU_XML = """
<node>
  <interface name="com.canonical.dbusmenu">
    <property name="Version" type="u" access="read"/>
    <property name="TextDirection" type="s" access="read"/>
    <property name="Status" type="s" access="read"/>
    <property name="IconThemePath" type="as" access="read"/>
    <method name="GetLayout">
      <arg name="parentId" type="i" direction="in"/>
      <arg name="recursionDepth" type="i" direction="in"/>
      <arg name="propertyNames" type="as" direction="in"/>
      <arg name="revision" type="u" direction="out"/>
      <arg name="layout" type="(ia{sv}av)" direction="out"/>
    </method>
    <method name="GetGroupProperties">
      <arg name="ids" type="ai" direction="in"/>
      <arg name="propertyNames" type="as" direction="in"/>
      <arg name="properties" type="a(ia{sv})" direction="out"/>
    </method>
    <method name="GetProperty">
      <arg name="id" type="i" direction="in"/>
      <arg name="name" type="s" direction="in"/>
      <arg name="value" type="v" direction="out"/>
    </method>
    <method name="Event">
      <arg name="id" type="i" direction="in"/>
      <arg name="eventId" type="s" direction="in"/>
      <arg name="data" type="v" direction="in"/>
      <arg name="timestamp" type="u" direction="in"/>
    </method>
    <method name="EventGroup">
      <arg name="events" type="a(isvu)" direction="in"/>
      <arg name="idErrors" type="ai" direction="out"/>
    </method>
    <method name="AboutToShow">
      <arg name="id" type="i" direction="in"/>
      <arg name="needUpdate" type="b" direction="out"/>
    </method>
    <method name="AboutToShowGroup">
      <arg name="ids" type="ai" direction="in"/>
      <arg name="updatesNeeded" type="ai" direction="out"/>
      <arg name="idErrors" type="ai" direction="out"/>
    </method>
    <signal name="ItemsPropertiesUpdated">
      <arg name="updatedProps" type="a(ia{sv})"/>
      <arg name="removedProps" type="a(ias)"/>
    </signal>
    <signal name="LayoutUpdated">
      <arg name="revision" type="u"/>
      <arg name="parent" type="i"/>
    </signal>
  </interface>
</node>
"""


class LinuxTray:
    """Cross-desktop Linux system tray: D-Bus SNI (GNOME/KDE/Waybar), AppIndicator, or Gtk.StatusIcon."""

    def __init__(self, widget, icon_path="", icon_theme_dir="", icon_argb=b"", icon_size=32):
        self.widget = widget
        self.icon_path = icon_path
        self.icon_theme_dir = icon_theme_dir
        self.icon_argb = icon_argb
        self.icon_size = icon_size or 32
        self.active = False
        self.bus = None
        self.sni_reg_id = 0
        self.menu_reg_id = 0
        self.revision = 1
        self.indicator = None
        self.status_icon = None

        if self._try_sni():
            self.active = True
        elif self._try_appindicator():
            self.active = True
        elif self._try_status_icon():
            self.active = True

    def _try_sni(self):
        try:
            bus = Gio.bus_get_sync(Gio.BusType.SESSION, None)
            res = bus.call_sync(
                "org.freedesktop.DBus",
                "/org/freedesktop/DBus",
                "org.freedesktop.DBus",
                "NameHasOwner",
                GLib.Variant("(s)", ("org.kde.StatusNotifierWatcher",)),
                None,
                Gio.DBusCallFlags.NONE,
                1500,
                None,
            )
            if not res.unpack()[0]:
                return False

            sni_info = Gio.DBusNodeInfo.new_for_xml(SNI_XML)
            menu_info = Gio.DBusNodeInfo.new_for_xml(DBUSMENU_XML)

            self.bus = bus
            self.sni_reg_id = bus.register_object(
                "/StatusNotifierItem",
                sni_info.interfaces[0],
                self._sni_method,
                self._sni_get_prop,
                None,
            )
            self.menu_reg_id = bus.register_object(
                "/MenuBar",
                menu_info.interfaces[0],
                self._menu_method,
                self._menu_get_prop,
                None,
            )
            bus.call_sync(
                "org.kde.StatusNotifierWatcher",
                "/StatusNotifierWatcher",
                "org.kde.StatusNotifierWatcher",
                "RegisterStatusNotifierItem",
                GLib.Variant("(s)", (bus.get_unique_name(),)),
                None,
                Gio.DBusCallFlags.NONE,
                1500,
                None,
            )
            return True
        except Exception:
            self._cleanup_sni()
            return False

    def _cleanup_sni(self):
        if self.bus is not None:
            if self.sni_reg_id:
                try:
                    self.bus.unregister_object(self.sni_reg_id)
                except Exception:
                    pass
                self.sni_reg_id = 0
            if self.menu_reg_id:
                try:
                    self.bus.unregister_object(self.menu_reg_id)
                except Exception:
                    pass
                self.menu_reg_id = 0
            self.bus = None

    def _sni_get_prop(self, _conn, _sender, _path, _iface, prop):
        pixmap = [(self.icon_size, self.icon_size, self.icon_argb)] if self.icon_argb else []
        props = {
            "Category": GLib.Variant("s", "ApplicationStatus"),
            "Id": GLib.Variant("s", "ai-quota-monitor"),
            "Title": GLib.Variant("s", self.widget.tr("AI 额度监控")),
            "Status": GLib.Variant("s", "Active"),
            "WindowId": GLib.Variant("u", 0),
            "IconName": GLib.Variant("s", "" if pixmap else "utilities-system-monitor"),
            "IconThemePath": GLib.Variant("s", self.icon_theme_dir or ""),
            "IconPixmap": GLib.Variant("a(iiay)", pixmap),
            "OverlayIconName": GLib.Variant("s", ""),
            "OverlayIconPixmap": GLib.Variant("a(iiay)", []),
            "AttentionIconName": GLib.Variant("s", ""),
            "AttentionIconPixmap": GLib.Variant("a(iiay)", []),
            "AttentionMovieName": GLib.Variant("s", ""),
            "ToolTip": GLib.Variant("(sa(iiay)ss)", ("", [], self.widget.tr("AI 额度监控"), self.widget.tr("点击显示或隐藏挂件"))),
            "ItemIsMenu": GLib.Variant("b", False),
            "Menu": GLib.Variant("o", "/MenuBar"),
        }
        return props.get(prop)

    def _sni_method(self, _conn, _sender, _path, _iface, method, _params, invocation):
        if method in ("Activate", "SecondaryActivate"):
            GLib.idle_add(self._toggle_widget)
        invocation.return_value(None)

    def _toggle_widget(self):
        self.widget.set_hidden(not self.widget.settings.get("hidden"))
        return False

    def _menu_items_map(self):
        toggle_label = self.widget.tr("显示挂件") if self.widget.settings.get("hidden") else self.widget.tr("隐藏挂件")
        return {
            1: {
                "label": GLib.Variant("s", toggle_label),
                "enabled": GLib.Variant("b", True),
                "visible": GLib.Variant("b", True),
            },
            2: {
                "label": GLib.Variant("s", self.widget.tr("打开设置和详情")),
                "enabled": GLib.Variant("b", True),
                "visible": GLib.Variant("b", True),
            },
            3: {
                "label": GLib.Variant("s", self.widget.tr("立即刷新")),
                "enabled": GLib.Variant("b", True),
                "visible": GLib.Variant("b", True),
            },
            4: {
                "type": GLib.Variant("s", "separator"),
                "visible": GLib.Variant("b", True),
            },
            5: {
                "label": GLib.Variant("s", self.widget.tr("退出")),
                "enabled": GLib.Variant("b", True),
                "visible": GLib.Variant("b", True),
            },
        }

    def _menu_get_prop(self, _conn, _sender, _path, _iface, prop):
        props = {
            "Version": GLib.Variant("u", 3),
            "TextDirection": GLib.Variant("s", "ltr"),
            "Status": GLib.Variant("s", "normal"),
            "IconThemePath": GLib.Variant("as", []),
        }
        return props.get(prop)

    def _dispatch_menu_id(self, item_id):
        if item_id == 1:
            self.widget.set_hidden(not self.widget.settings.get("hidden"))
        elif item_id == 2:
            self.widget.open_dashboard(self.widget.app_url)
        elif item_id == 3:
            emit({"cmd": "refresh"})
        elif item_id == 5:
            self.widget.quit_app()
        return False

    def _menu_method(self, _conn, _sender, _path, _iface, method, params, invocation):
        items = self._menu_items_map()
        if method == "GetLayout":
            parent_id, depth, _prop_names = params.unpack()
            if parent_id == 0:
                children = []
                if depth != 0:
                    for item_id in (1, 2, 3, 4, 5):
                        children.append(GLib.Variant("(ia{sv}av)", (item_id, items[item_id], [])))
                root_props = {"children-display": GLib.Variant("s", "submenu")}
                layout = (0, root_props, children)
            else:
                layout = (parent_id, items.get(parent_id, {}), [])
            invocation.return_value(GLib.Variant("(u(ia{sv}av))", (self.revision, layout)))
            return
        if method == "GetGroupProperties":
            ids, _prop_names = params.unpack()
            out = [(i, items[i]) for i in ids if i in items]
            invocation.return_value(GLib.Variant("(a(ia{sv}))", (out,)))
            return
        if method == "GetProperty":
            item_id, name = params.unpack()
            val = items.get(item_id, {}).get(name, GLib.Variant("s", ""))
            invocation.return_value(GLib.Variant("(v)", (val,)))
            return
        if method == "Event":
            item_id, event_id, _data, _ts = params.unpack()
            if event_id == "clicked":
                GLib.idle_add(self._dispatch_menu_id, item_id)
            invocation.return_value(None)
            return
        if method == "EventGroup":
            events = params.unpack()[0]
            for item_id, event_id, _data, _ts in events:
                if event_id == "clicked":
                    GLib.idle_add(self._dispatch_menu_id, item_id)
            invocation.return_value(GLib.Variant("(ai)", ([],)))
            return
        if method == "AboutToShow":
            invocation.return_value(GLib.Variant("(b)", (False,)))
            return
        if method == "AboutToShowGroup":
            invocation.return_value(GLib.Variant("(aiai)", ([], [])))
            return
        invocation.return_value(None)

    def _try_appindicator(self):
        if AppIndicator is None:
            return False
        try:
            self.indicator = AppIndicator.Indicator.new(
                "ai-quota-monitor",
                "ai-quota-monitor" if self.icon_theme_dir else "utilities-system-monitor",
                AppIndicator.IndicatorCategory.APPLICATION_STATUS,
            )
            if self.icon_theme_dir:
                self.indicator.set_icon_theme_path(self.icon_theme_dir)
                self.indicator.set_icon_full("ai-quota-monitor", self.widget.tr("AI 额度监控"))
            self.indicator.set_status(AppIndicator.IndicatorStatus.ACTIVE)
            self.indicator.set_title(self.widget.tr("AI 额度监控"))
            self._rebuild_appindicator_menu()
            return True
        except Exception:
            self.indicator = None
            return False

    def _rebuild_appindicator_menu(self):
        if self.indicator is None:
            return
        menu = self._build_gtk_menu()
        self.indicator.set_menu(menu)

    def _try_status_icon(self):
        try:
            if self.icon_path:
                icon = Gtk.StatusIcon.new_from_file(self.icon_path)
            else:
                icon = Gtk.StatusIcon.new_from_icon_name("utilities-system-monitor")
            icon.set_tooltip_text(self.widget.tr("AI 额度监控：点击显示或隐藏，右键打开菜单"))
            icon.connect("activate", lambda *_: self.widget.set_hidden(not self.widget.settings.get("hidden")))
            icon.connect("popup-menu", self._on_status_icon_popup)
            icon.set_visible(True)
            self.status_icon = icon
            return True
        except Exception:
            self.status_icon = None
            return False

    def _on_status_icon_popup(self, _icon, button, activate_time):
        menu = self._build_gtk_menu()
        menu.popup(None, None, None, None, button, activate_time)

    def _build_gtk_menu(self):
        menu = Gtk.Menu()
        toggle_label = self.widget.tr("显示挂件") if self.widget.settings.get("hidden") else self.widget.tr("隐藏挂件")
        item_toggle = Gtk.MenuItem(label=toggle_label)
        item_toggle.connect("activate", lambda *_: self.widget.set_hidden(not self.widget.settings.get("hidden")))
        menu.append(item_toggle)

        item_dash = Gtk.MenuItem(label=self.widget.tr("打开设置和详情"))
        item_dash.connect("activate", lambda *_: self.widget.open_dashboard(self.widget.app_url))
        menu.append(item_dash)

        item_ref = Gtk.MenuItem(label=self.widget.tr("立即刷新"))
        item_ref.connect("activate", lambda *_: emit({"cmd": "refresh"}))
        menu.append(item_ref)

        menu.append(Gtk.SeparatorMenuItem())

        item_quit = Gtk.MenuItem(label=self.widget.tr("退出"))
        item_quit.connect("activate", lambda *_: self.widget.quit_app())
        menu.append(item_quit)

        menu.show_all()
        return menu

    def update(self):
        if self.status_icon is not None:
            self.status_icon.set_tooltip_text(self.widget.tr("AI 额度监控：点击显示或隐藏，右键打开菜单"))
        if self.bus is not None and self.menu_reg_id:
            self.revision += 1
            try:
                self.bus.emit_signal(
                    None,
                    "/MenuBar",
                    "com.canonical.dbusmenu",
                    "LayoutUpdated",
                    GLib.Variant("(ui)", (self.revision, 0)),
                )
            except Exception:
                pass
        elif self.indicator is not None:
            self._rebuild_appindicator_menu()

    def destroy(self):
        self._cleanup_sni()
        if self.status_icon is not None:
            try:
                self.status_icon.set_visible(False)
            except Exception:
                pass
            self.status_icon = None
        self.indicator = None
        self.active = False


class DashboardWindow:
    """Standalone WebKit2 window for Settings & Details (no external browser needed)."""

    def __init__(self, app_url, icon_path="", translate=None):
        self.app_url = app_url
        self.translate = translate or (lambda text: text)
        self.icon_path = icon_path
        self.app_origin = self._origin(app_url)
        self.win = None
        self.webview = None

    @staticmethod
    def _origin(url):
        p = urlparse(url)
        return (p.scheme, p.netloc)

    def open(self, target_url):
        if WebKit2 is None:
            emit({"cmd": "open_url", "url": target_url})
            return
        if self.win is None:
            self.win = Gtk.Window(title=self.translate("AI 额度监控"))
            self.win.set_default_size(1100, 760)
            self.win.set_position(Gtk.WindowPosition.CENTER)
            if self.icon_path:
                try:
                    self.win.set_icon_from_file(self.icon_path)
                except Exception:
                    pass
            self.win.connect("delete-event", self._on_delete)
            self.webview = WebKit2.WebView()
            self.webview.connect("decide-policy", self._on_decide_policy)
            self.webview.connect("create", self._on_create)
            self.win.add(self.webview)
        self.webview.load_uri(target_url)
        self.win.show_all()
        self.win.present()

    def _on_delete(self, widget, _event):
        widget.hide()
        return True

    def _on_decide_policy(self, _webview, decision, decision_type):
        if decision_type == WebKit2.PolicyDecisionType.NAVIGATION_ACTION:
            nav = decision.get_navigation_action()
            uri = nav.get_request().get_uri()
            if uri and self._origin(uri) != self.app_origin and uri.startswith(("http://", "https://")):
                decision.ignore()
                self._open_external(uri)
                return True
        return False

    def _on_create(self, _webview, nav_action):
        uri = nav_action.get_request().get_uri()
        if uri:
            if self._origin(uri) == self.app_origin:
                self.webview.load_uri(uri)
            else:
                self._open_external(uri)
        return None

    @staticmethod
    def _open_external(uri):
        try:
            subprocess.Popen(["xdg-open", uri], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        except Exception:
            emit({"cmd": "open_url", "url": uri})

    def destroy(self):
        if self.win is not None:
            self.win.destroy()
            self.win = None
            self.webview = None


class QuotaWidget(Gtk.Window):
    def __init__(self):
        super().__init__(type=Gtk.WindowType.TOPLEVEL)
        self.set_title("AI 额度监控挂件")
        self.set_decorated(False)
        self.set_resizable(False)
        self.set_keep_above(True)
        self.set_size_request(W_WIDGET, -1)

        screen = self.get_screen()
        visual = screen.get_rgba_visual()
        if visual is not None and screen.is_composited():
            self.set_visual(visual)

        self.get_style_context().add_class("quota-root")
        self.css_provider = Gtk.CssProvider()
        Gtk.StyleContext.add_provider_for_screen(
            screen, self.css_provider, Gtk.STYLE_PROVIDER_PRIORITY_APPLICATION
        )

        self.app_url = ""
        self.groups = []
        self.translations = {}
        self.reset_labels = []
        self.reset_widgets = []
        self.settings = {
            "x": 80,
            "y": 80,
            "positioned": False,
            "light": False,
            "opacity": 80,
            "hidden": False,
            "accounts": {},
        }
        self.warn_below = 20.0
        self.updated = ""
        self.refreshing = False
        self.dashboard = None
        self.tray = None
        self.icon_path = ""
        self.positioned_once = False
        self.pos_save_timer = None
        self.last_pos = None
        self.last_theme_key = None

        self._build_ui()
        self._apply_theme()

        self.add_events(Gdk.EventMask.BUTTON_PRESS_MASK)
        self.connect("button-press-event", self.on_window_button_press)
        self.connect("delete-event", self.on_delete_event)
        self.connect("configure-event", self.on_configure)

    def _build_ui(self):
        self.shell = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=0)
        self.shell.get_style_context().add_class("quota-shell")
        self.add(self.shell)

        # Header (drag handle + actions)
        header_box = Gtk.Box(orientation=Gtk.Orientation.HORIZONTAL, spacing=6)
        header_box.get_style_context().add_class("quota-header")

        drag_eb = Gtk.EventBox()
        drag_eb.set_visible_window(False)
        drag_eb.add_events(Gdk.EventMask.BUTTON_PRESS_MASK)
        drag_eb.connect("button-press-event", self.on_header_button_press)

        drag_inner = Gtk.Box(orientation=Gtk.Orientation.HORIZONTAL, spacing=6)
        # 3-bar mini logo
        icon_box = Gtk.Box(orientation=Gtk.Orientation.HORIZONTAL, spacing=2)
        icon_box.set_valign(Gtk.Align.END)
        icon_box.set_margin_bottom(3)
        for bh in (5, 11, 8):
            bar = Gtk.Box()
            bar.set_size_request(2, bh)
            bar.set_valign(Gtk.Align.END)
            bar.get_style_context().add_class("quota-bar-icon")
            icon_box.pack_start(bar, False, False, 0)
        drag_inner.pack_start(icon_box, False, False, 0)

        self.title_lbl = Gtk.Label(label="额度监控")
        self.title_lbl.get_style_context().add_class("quota-title")
        self.title_lbl.set_xalign(0)
        drag_inner.pack_start(self.title_lbl, False, False, 0)

        self.stamp_lbl = Gtk.Label(label="")
        self.stamp_lbl.get_style_context().add_class("quota-stamp")
        self.stamp_lbl.set_xalign(1)
        self.stamp_lbl.set_ellipsize(Pango.EllipsizeMode.END)
        drag_inner.pack_end(self.stamp_lbl, True, True, 0)

        drag_eb.add(drag_inner)
        header_box.pack_start(drag_eb, True, True, 0)

        actions = Gtk.Box(orientation=Gtk.Orientation.HORIZONTAL, spacing=0)
        self.action_tips = []
        for icon, tip, cb in (
            ("↻", "立即刷新", lambda *_: emit({"cmd": "refresh"})),
            ("⚙", "打开设置和详情", lambda *_: self.open_dashboard(self.app_url)),
            ("−", "隐藏或最小化", lambda *_: self.minimize_or_hide()),
        ):
            btn = Gtk.Button(label=icon)
            btn.set_relief(Gtk.ReliefStyle.NONE)
            btn.set_focus_on_click(False)
            btn.set_tooltip_text(tip)
            self.action_tips.append((btn, tip))
            btn.get_style_context().add_class("quota-action")
            btn.connect("clicked", cb)
            actions.pack_start(btn, False, False, 0)
        header_box.pack_end(actions, False, False, 0)
        self.shell.pack_start(header_box, False, False, 0)

        # Scrollable body
        self.scrolled = Gtk.ScrolledWindow()
        self.scrolled.set_policy(Gtk.PolicyType.NEVER, Gtk.PolicyType.AUTOMATIC)
        self.scrolled.set_propagate_natural_height(True)
        self.scrolled.set_max_content_height(MAX_WIDGET_HEIGHT - 44)
        self.scrolled.get_style_context().add_class("quota-scroll")

        self.list_box = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=0)
        self.list_box.get_style_context().add_class("quota-list")
        self.scrolled.add(self.list_box)
        self.shell.pack_start(self.scrolled, True, True, 0)

    def _apply_theme(self):
        light = bool(self.settings.get("light"))
        opacity = max(40, min(100, int(self.settings.get("opacity") or 80)))
        key = (light, opacity)
        if key == self.last_theme_key:
            return
        self.last_theme_key = key
        css = build_css(light, opacity)
        self.css_provider.load_from_data(css.encode("utf-8"))

    def _has_tray(self):
        return self.tray is not None and self.tray.active

    def _ensure_tray(self, msg):
        if self.tray is not None:
            return
        icon_path = msg.get("icon_path") or ""
        icon_theme_dir = msg.get("icon_theme_dir") or ""
        icon_size = int(msg.get("icon_size") or 32)
        icon_argb = b""
        if msg.get("icon_argb"):
            try:
                icon_argb = base64.b64decode(msg["icon_argb"])
            except Exception:
                icon_argb = b""
        if icon_path:
            self.icon_path = icon_path
            try:
                self.set_icon_from_file(icon_path)
            except Exception:
                pass
        self.tray = LinuxTray(
            self,
            icon_path=icon_path,
            icon_theme_dir=icon_theme_dir,
            icon_argb=icon_argb,
            icon_size=icon_size,
        )

    def _rebuild_tray_menu(self):
        if self.tray is not None:
            self.tray.update()

    def selected_account(self, group):
        accounts = group.get("Accounts") or []
        sel = (self.settings.get("accounts") or {}).get(group.get("ID", ""))
        for acc in accounts:
            if acc.get("id") == sel:
                return acc
        return accounts[0] if accounts else {}

    def tr(self, text):
        return self.translations.get(text, text)

    def apply_state(self, msg):
        self.translations = msg.get("translations") or {}
        self.set_title(self.tr("AI 额度监控挂件"))
        self.title_lbl.set_text(self.tr("额度监控"))
        for button, tip in self.action_tips:
            button.set_tooltip_text(self.tr(tip))
        if self.dashboard is not None and self.dashboard.win is not None:
            self.dashboard.win.set_title(self.tr("AI 额度监控"))
        self._ensure_tray(msg)
        if msg.get("app_url"):
            self.app_url = msg["app_url"]
            if self.dashboard is None:
                self.dashboard = DashboardWindow(self.app_url, icon_path=self.icon_path, translate=self.tr)
        self.groups = msg.get("groups") or []
        self.reset_labels = msg.get("reset_labels") or []
        incoming_settings = msg.get("settings") or {}
        if incoming_settings:
            self.settings.update(incoming_settings)
            if self.settings.get("accounts") is None:
                self.settings["accounts"] = {}
        self.warn_below = float(msg.get("warn_below") or 20.0)
        self.updated = msg.get("updated") or ""
        self.refreshing = bool(msg.get("refreshing"))

        self._apply_theme()
        self.stamp_lbl.set_text(self.tr("更新中") if self.refreshing else self.updated)
        self._rebuild_cards()

        if not self.positioned_once:
            self.positioned_once = True
            if self.settings.get("positioned"):
                x, y = int(self.settings.get("x", 80)), int(self.settings.get("y", 80))
                if x > 0 or y > 0:
                    self.move(x, y)
            if self.settings.get("hidden") and self._has_tray():
                self.hide()
            else:
                self.show_all()
                self.present()
        else:
            if not (self.settings.get("hidden") and self._has_tray()):
                self.list_box.show_all()
        self._rebuild_tray_menu()

    def _rebuild_cards(self):
        self.reset_widgets = []
        for child in self.list_box.get_children():
            self.list_box.remove(child)

        if not self.groups:
            text = self.tr("正在读取额度…") if (self.refreshing or not self.updated) else self.tr("暂无启用的采集源")
            lbl = Gtk.Label(label=text)
            lbl.set_xalign(0)
            lbl.set_margin_top(6)
            lbl.set_margin_bottom(6)
            lbl.get_style_context().add_class("quota-msg")
            self.list_box.pack_start(lbl, False, False, 0)
            return

        total = len(self.groups)
        for idx, group in enumerate(self.groups):
            card = self._build_card(group, idx, is_last=(idx == total - 1))
            self.list_box.pack_start(card, False, False, 0)

    def _reset_text(self, group_index, account_index, window_index):
        try:
            return self.reset_labels[group_index][account_index][window_index] or ""
        except (IndexError, TypeError):
            return ""

    def update_countdowns(self, msg):
        self.reset_labels = msg.get("reset_labels") or []
        for group_index, account_index, window_index, label in self.reset_widgets:
            label.set_text(self._reset_text(group_index, account_index, window_index))

    def _build_card(self, group, group_index, is_last):
        snap = self.selected_account(group)
        card_box = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=3)
        card_box.get_style_context().add_class("quota-card-last" if is_last else "quota-card")

        # Top row: provider name + account selector
        top_row = Gtk.Box(orientation=Gtk.Orientation.HORIZONTAL, spacing=6)
        raw_name = group.get("Name") or ""
        name = SHORT_NAMES.get(raw_name, raw_name)
        name_lbl = Gtk.Label(label=name)
        name_lbl.set_xalign(0)
        name_lbl.set_ellipsize(Pango.EllipsizeMode.END)
        name_lbl.get_style_context().add_class("quota-provider")
        top_row.pack_start(name_lbl, False, False, 0)

        account = snap.get("account") or self.tr("账号未识别")
        windows = snap.get("windows") or []
        extras = snap.get("extras") or []
        if snap.get("status") == "unavailable" and (windows or extras):
            account = self.tr("旧 · ") + account

        accounts = group.get("Accounts") or []
        account_index = next((i for i, account in enumerate(accounts) if account is snap), 0)
        if len(accounts) > 1:
            acc_btn = Gtk.Button()
            acc_btn.set_relief(Gtk.ReliefStyle.NONE)
            acc_btn.set_focus_on_click(False)
            acc_btn.get_style_context().add_class("quota-account-btn")
            acc_lbl = Gtk.Label(label=account + " ▾")
            acc_lbl.set_xalign(1)
            acc_lbl.set_ellipsize(Pango.EllipsizeMode.END)
            acc_lbl.set_max_width_chars(22)
            acc_btn.add(acc_lbl)
            acc_btn.connect("clicked", lambda btn, g=group: self.show_account_menu(g, btn))
            top_row.pack_end(acc_btn, False, False, 0)
        else:
            acc_lbl = Gtk.Label(label=account)
            acc_lbl.set_xalign(1)
            acc_lbl.set_ellipsize(Pango.EllipsizeMode.END)
            acc_lbl.set_max_width_chars(22)
            acc_lbl.get_style_context().add_class("quota-account")
            top_row.pack_end(acc_lbl, True, True, 0)

        card_box.pack_start(top_row, False, False, 0)

        # Clickable metrics body -> open details
        body_eb = Gtk.EventBox()
        body_eb.set_visible_window(False)
        body_eb.add_events(Gdk.EventMask.BUTTON_PRESS_MASK)
        body_eb.connect("button-press-event", self._on_card_click, snap)

        metrics = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=3)
        for window_index, win in enumerate(windows[:4]):
            row = Gtk.Box(orientation=Gtk.Orientation.HORIZONTAL, spacing=6)
            label = compact_label(win.get("label") or win.get("model") or "")
            lbl = Gtk.Label(label=label)
            lbl.set_xalign(0)
            lbl.set_ellipsize(Pango.EllipsizeMode.END)
            lbl.get_style_context().add_class("quota-label")
            labels = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=0)
            labels.pack_start(lbl, False, False, 0)
            reset = self._reset_text(group_index, account_index, window_index)
            if reset:
                reset_lbl = Gtk.Label(label=reset)
                reset_lbl.set_xalign(0)
                reset_lbl.set_ellipsize(Pango.EllipsizeMode.END)
                reset_lbl.get_style_context().add_class("quota-reset")
                labels.pack_start(reset_lbl, False, False, 0)
                self.reset_widgets.append((group_index, account_index, window_index, reset_lbl))
            row.pack_start(labels, True, True, 0)

            rem = float(win.get("remaining_pct") or 0.0)
            bar_cls, val_cls = "quota-bar", "quota-value"
            if rem <= 0:
                bar_cls, val_cls = "quota-bar-empty", "quota-value-empty"
            elif rem <= self.warn_below:
                bar_cls, val_cls = "quota-bar-low", "quota-value-low"

            pbar = Gtk.ProgressBar()
            pbar.set_fraction(clamp_pct(rem) / 100.0)
            pbar.set_size_request(76, 4)
            pbar.set_valign(Gtk.Align.START)
            pbar.set_margin_top(7)
            pbar.get_style_context().add_class(bar_cls)
            row.pack_start(pbar, False, False, 0)

            pct_str = f"{rem:.1f}".removesuffix(".0") + "%"
            val = Gtk.Label(label=pct_str)
            val.set_xalign(1)
            val.set_valign(Gtk.Align.START)
            val.set_width_chars(5)
            val.get_style_context().add_class(val_cls)
            row.pack_start(val, False, False, 0)
            metrics.pack_start(row, False, False, 0)

        shown = min(len(windows), 4)
        for extra in extras[: max(0, 4 - shown)]:
            row = Gtk.Box(orientation=Gtk.Orientation.HORIZONTAL, spacing=6)
            lbl = Gtk.Label(label=compact_label(extra.get("label") or ""))
            lbl.set_xalign(0)
            lbl.set_ellipsize(Pango.EllipsizeMode.END)
            lbl.get_style_context().add_class("quota-label")
            row.pack_start(lbl, True, True, 0)

            val = Gtk.Label(label=extra.get("value") or "")
            val.set_xalign(1)
            val.get_style_context().add_class("quota-value")
            row.pack_end(val, False, False, 0)
            metrics.pack_start(row, False, False, 0)

        if not windows and not extras:
            msg = snap.get("message") or (self.tr("正在读取额度…") if snap.get("status") == "loading" else self.tr("暂无额度数据"))
            lbl = Gtk.Label(label=msg)
            lbl.set_xalign(0)
            lbl.set_ellipsize(Pango.EllipsizeMode.END)
            lbl.get_style_context().add_class("quota-msg")
            metrics.pack_start(lbl, False, False, 0)

        body_eb.add(metrics)
        card_box.pack_start(body_eb, False, False, 0)
        return card_box

    def _on_card_click(self, _widget, event, snap):
        if event.button == 3:
            self.show_context_menu(event)
            return True
        if event.button == 1:
            self.open_details(snap)
            return True
        return False

    def on_header_button_press(self, _widget, event):
        if event.button == 3:
            self.show_context_menu(event)
            return True
        if event.button == 1:
            self.begin_move_drag(event.button, int(event.x_root), int(event.y_root), event.time)
            return True
        return False

    def on_window_button_press(self, _widget, event):
        if event.button == 3:
            self.show_context_menu(event)
            return True
        return False

    def on_configure(self, _widget, _event):
        x, y = self.get_position()
        if (x, y) != self.last_pos and self.positioned_once and (x > 0 or y > 0):
            self.last_pos = (x, y)
            if self.pos_save_timer is not None:
                GLib.source_remove(self.pos_save_timer)
            self.pos_save_timer = GLib.timeout_add(400, self._flush_position, x, y)
        return False

    def _flush_position(self, x, y):
        self.pos_save_timer = None
        emit({"cmd": "set_position", "x": int(x), "y": int(y)})
        return False

    def on_delete_event(self, _widget, _event):
        if self._has_tray():
            self.set_hidden(True)
            return True
        self.quit_app()
        return True

    def minimize_or_hide(self):
        if self._has_tray():
            self.set_hidden(True)
        else:
            self.iconify()

    def set_hidden(self, hidden):
        self.settings["hidden"] = hidden
        if hidden:
            self.hide()
        else:
            self.show_all()
            self.present()
        emit({"cmd": "set_hidden", "hidden": hidden})
        self._rebuild_tray_menu()

    def open_dashboard(self, target_url):
        if not target_url:
            return
        if self.dashboard is None:
            self.dashboard = DashboardWindow(self.app_url or target_url, icon_path=self.icon_path, translate=self.tr)
        self.dashboard.open(target_url)

    def open_details(self, snap):
        if not self.app_url or not snap.get("id"):
            return
        self.open_dashboard(self.app_url + "/?source=" + quote(snap["id"], safe=""))

    def show_account_menu(self, group, anchor_btn):
        accounts = group.get("Accounts") or []
        if len(accounts) < 2:
            self.open_details(self.selected_account(group))
            return
        menu = Gtk.Menu()
        selected = self.selected_account(group)
        for acc in accounts:
            label = acc.get("account") or acc.get("name") or acc.get("id")
            item = Gtk.CheckMenuItem(label=label)
            item.set_active(acc.get("id") == selected.get("id"))
            item.connect(
                "activate",
                lambda _m, gid=group.get("ID", ""), aid=acc.get("id", ""): emit(
                    {"cmd": "select_account", "group_id": gid, "account_id": aid}
                ),
            )
            menu.append(item)
        menu.show_all()
        menu.popup_at_widget(anchor_btn, Gdk.Gravity.SOUTH_EAST, Gdk.Gravity.NORTH_EAST, None)

    def show_context_menu(self, event):
        menu = Gtk.Menu()
        hide_label = self.tr("隐藏挂件") if self._has_tray() else self.tr("最小化挂件")
        item_hide = Gtk.MenuItem(label=hide_label)
        item_hide.connect("activate", lambda *_: self.minimize_or_hide())
        menu.append(item_hide)

        item_dash = Gtk.MenuItem(label=self.tr("打开设置和详情"))
        item_dash.connect("activate", lambda *_: self.open_dashboard(self.app_url))
        menu.append(item_dash)

        item_ref = Gtk.MenuItem(label=self.tr("立即刷新"))
        item_ref.connect("activate", lambda *_: emit({"cmd": "refresh"}))
        menu.append(item_ref)

        op_menu = Gtk.Menu()
        cur_op = int(self.settings.get("opacity") or 80)
        for val in (40, 60, 80, 90, 100):
            op_item = Gtk.CheckMenuItem(label=f"{val}%")
            op_item.set_active(val == cur_op)
            op_item.connect("activate", lambda m, v=val: m.get_active() and emit({"cmd": "set_opacity", "opacity": v}))
            op_menu.append(op_item)
        item_op = Gtk.MenuItem(label=self.tr("不透明度"))
        item_op.set_submenu(op_menu)
        menu.append(item_op)

        item_light = Gtk.CheckMenuItem(label=self.tr("浅色外观"))
        item_light.set_active(bool(self.settings.get("light")))
        item_light.connect("toggled", lambda m: emit({"cmd": "set_light", "light": m.get_active()}))
        menu.append(item_light)

        menu.append(Gtk.SeparatorMenuItem())

        item_quit = Gtk.MenuItem(label=self.tr("退出"))
        item_quit.connect("activate", lambda *_: self.quit_app())
        menu.append(item_quit)

        menu.show_all()
        menu.popup_at_pointer(event)

    def quit_app(self):
        if self.tray is not None:
            self.tray.destroy()
        if self.dashboard is not None:
            self.dashboard.destroy()
        emit({"cmd": "quit"})
        Gtk.main_quit()


def start_stdin_reader(widget):
    def _reader():
        for raw in sys.stdin:
            line = raw.strip()
            if not line:
                continue
            try:
                msg = json.loads(line)
            except Exception:
                continue
            if msg.get("type") == "quit":
                GLib.idle_add(Gtk.main_quit)
                return
            if msg.get("type") == "state":
                GLib.idle_add(widget.apply_state, msg)
            elif msg.get("type") == "countdowns":
                GLib.idle_add(widget.update_countdowns, msg)
        GLib.idle_add(Gtk.main_quit)

    t = threading.Thread(target=_reader, daemon=True)
    t.start()


def main():
    GLib.set_prgname("ai-quota-monitor")
    GLib.set_application_name("AI 额度监控")
    ok, _ = Gtk.init_check([])
    if not ok:
        sys.stderr.write("无法连接到图形显示服务 / Could not connect to the display server (Wayland/X11)\n")
        sys.exit(1)
    signal.signal(signal.SIGINT, lambda *_: GLib.idle_add(Gtk.main_quit))
    signal.signal(signal.SIGTERM, lambda *_: GLib.idle_add(Gtk.main_quit))
    widget = QuotaWidget()
    start_stdin_reader(widget)
    Gtk.main()


if __name__ == "__main__":
    main()
