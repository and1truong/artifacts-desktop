package app

// The lock of weblock.go on macOS. MyGo has no hook for the preferences of a
// web view, so it is reached through the window: contentView, its WKWebView,
// configuration.preferences (the configuration is a copy, the preferences are
// those of the view). The features are turned off with private interfaces of
// WebKit, verified on macOS 27.2.1; where one is missing, locking fails.

import (
	"errors"
	"fmt"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

// lockedFeatures are the keys of the features of WebKit that are turned off.
var lockedFeatures = []string{"LinkPreconnect", "PeerConnectionEnabled"}

// The proxy of the web view of a capture: the discard port of this machine,
// where nothing listens by default. That is no guarantee: macOS lets any user
// listen on 0.0.0.0:9, and a program of this machine that does is given what a
// capture fetches, and could pass it on.
const (
	deadProxyHost = "127.0.0.1"
	deadProxyPort = "9"
)

// lockWebView turns the lockedFeatures off in the web view of w.
func lockWebView(w *mygo.Window) error {
	// An error until it ran: RunOnMain drops the call once the app has quit.
	err := errors.New("web view lock: not run")
	onWebView(w, &err, func(config objc.ID) error {
		return lockPreferences(objc.GetClass("WKPreferences"), config.Send(selector("preferences")))
	})
	return err
}

// proxyNowhere puts a dead proxy on the data store of the web view of w, which
// must be a store of its own: nothing it fetches leaves the machine. That stops
// the DNS lookups of <link rel=dns-prefetch> too, which the lock does not.
func proxyNowhere(w *mygo.Window) error {
	err := errors.New("dead proxy: not run")
	onWebView(w, &err, func(config objc.ID) error {
		return setDeadProxy(config.Send(selector("websiteDataStore")))
	})
	return err
}

// onWebView runs on the main thread use with the configuration of the web view
// of w, and leaves in err what came of it.
func onWebView(w *mygo.Window, err *error, use func(config objc.ID) error) {
	mygo.RunOnMain(func() {
		pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(selector("new"))
		defer pool.Send(selector("drain"))
		config, failed := webViewConfiguration(objc.ID(w.NativeHandle()))
		if failed != nil {
			*err = failed
			return
		}
		*err = use(config)
	})
}

// webViewConfiguration returns that of the one web view of an NSWindow.
func webViewConfiguration(window objc.ID) (objc.ID, error) {
	if window == 0 {
		return 0, errors.New("no native window")
	}
	webView := objc.GetClass("WKWebView")
	var found []objc.ID
	for _, view := range elements(window.Send(selector("contentView")).Send(selector("subviews"))) {
		if objc.Send[bool](view, selector("isKindOfClass:"), webView) {
			found = append(found, view)
		}
	}
	if len(found) != 1 {
		return 0, fmt.Errorf("%d web views in the window, want 1", len(found))
	}
	return found[0].Send(selector("configuration")), nil
}

// lockPreferences turns the lockedFeatures off in prefs, an instance of class,
// which is WKPreferences, and reads them back.
func lockPreferences(class objc.Class, prefs objc.ID) error {
	if !responds(objc.ID(class), "_features") {
		return errors.New("+[WKPreferences _features] is missing")
	}
	for _, name := range []string{"_setEnabled:forFeature:", "_isEnabledForFeature:"} {
		if !responds(prefs, name) {
			return fmt.Errorf("-[WKPreferences %s] is missing", name)
		}
	}
	features := map[string]objc.ID{}
	for _, feature := range elements(objc.ID(class).Send(selector("_features"))) {
		if responds(feature, "key") {
			features[objc.Send[string](feature.Send(selector("key")), selector("UTF8String"))] = feature
		}
	}
	for _, key := range lockedFeatures {
		feature, ok := features[key]
		if !ok {
			return fmt.Errorf("WebKit has no feature %s", key)
		}
		prefs.Send(selector("_setEnabled:forFeature:"), false, feature)
		if objc.Send[bool](prefs, selector("_isEnabledForFeature:"), feature) {
			return fmt.Errorf("WebKit feature %s stays on", key)
		}
	}
	return nil
}

// setDeadProxy makes the dead proxy that of a WKWebsiteDataStore.
func setDeadProxy(store objc.ID) error {
	// Never that of the app's windows, which is on disk unless a run has its
	// own data directory.
	if !responds(store, "isPersistent") || objc.Send[bool](store, selector("isPersistent")) {
		return errors.New("the web view has no data store of its own")
	}
	if !responds(store, "setProxyConfigurations:") {
		return errors.New("-[WKWebsiteDataStore setProxyConfigurations:] is missing (macOS 14)")
	}
	network, err := purego.Dlopen("/System/Library/Frameworks/Network.framework/Network", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	var createHost func(host, port string) uintptr
	var createSOCKS func(endpoint uintptr) uintptr
	var release func(object uintptr)
	for name, function := range map[string]any{
		"nw_endpoint_create_host":        &createHost,
		"nw_proxy_config_create_socksv5": &createSOCKS,
		"nw_release":                     &release,
	} {
		address, err := purego.Dlsym(network, name)
		if err != nil {
			return err
		}
		purego.RegisterFunc(function, address)
	}
	endpoint := createHost(deadProxyHost, deadProxyPort)
	if endpoint == 0 {
		return errors.New("no endpoint for the dead proxy")
	}
	defer release(endpoint)
	proxy := createSOCKS(endpoint)
	if proxy == 0 {
		return errors.New("no configuration for the dead proxy")
	}
	defer release(proxy)
	list := objc.ID(objc.GetClass("NSArray")).Send(selector("arrayWithObject:"), proxy)
	store.Send(selector("setProxyConfigurations:"), list)
	if set := len(elements(store.Send(selector("proxyConfigurations")))); set != 1 {
		return fmt.Errorf("the data store has %d proxies, want the dead one", set)
	}
	return nil
}

func selector(name string) objc.SEL { return objc.RegisterName(name) }

// responds reports whether object, which may be nil, has a method.
func responds(object objc.ID, name string) bool {
	return object != 0 && objc.Send[bool](object, selector("respondsToSelector:"), selector(name))
}

// elements are those of an NSArray, which may be nil.
func elements(array objc.ID) []objc.ID {
	if array == 0 {
		return nil
	}
	out := make([]objc.ID, objc.Send[uint](array, selector("count")))
	for i := range out {
		out[i] = array.Send(selector("objectAtIndex:"), uint(i))
	}
	return out
}
