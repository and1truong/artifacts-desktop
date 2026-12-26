package app

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// fakeWebKit is what a fake WKPreferences does.
type fakeWebKit struct {
	// without is the selector it lacks.
	without string
	// keys are those of its features.
	keys []string
	// stuck makes the setter do nothing.
	stuck bool
}

var fakeClasses atomic.Int32

func fakeClass(t *testing.T, methods []objc.MethodDef) objc.Class {
	t.Helper()
	name := fmt.Sprintf("ArtWebLockFake%d", fakeClasses.Add(1))
	class, err := objc.RegisterClass(name, objc.GetClass("NSObject"), nil, nil, methods)
	if err != nil {
		t.Fatal(err)
	}
	return class
}

// fake builds the classes of fakeWebKit and returns that of the preferences,
// an instance of it and the keys of the features that are off.
func fake(t *testing.T, f fakeWebKit) (objc.Class, objc.ID, func() []string) {
	t.Helper()
	if _, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
		t.Fatal(err)
	}
	new := func(class objc.Class) objc.ID { return objc.ID(class).Send(selector("new")) }
	keys := map[objc.ID]string{}
	featureClass := fakeClass(t, []objc.MethodDef{{Cmd: selector("key"), Fn: func(self objc.ID, _ objc.SEL) objc.ID {
		return objc.ID(objc.GetClass("NSString")).Send(selector("stringWithUTF8String:"), keys[self])
	}}})
	features := new(objc.GetClass("NSMutableArray"))
	for _, key := range f.keys {
		feature := new(featureClass)
		keys[feature] = key
		features.Send(selector("addObject:"), feature)
	}
	off := map[objc.ID]bool{}
	var methods []objc.MethodDef
	if f.without != "_setEnabled:forFeature:" {
		methods = append(methods, objc.MethodDef{Cmd: selector("_setEnabled:forFeature:"), Fn: func(_ objc.ID, _ objc.SEL, on bool, feature objc.ID) {
			if !f.stuck {
				off[feature] = !on
			}
		}})
	}
	if f.without != "_isEnabledForFeature:" {
		methods = append(methods, objc.MethodDef{Cmd: selector("_isEnabledForFeature:"), Fn: func(_ objc.ID, _ objc.SEL, feature objc.ID) bool {
			return !off[feature]
		}})
	}
	class := fakeClass(t, methods)
	if f.without != "_features" {
		// A method of the class is one of its class.
		if !objc.ID(class).Class().AddMethod(selector("_features"), objc.NewIMP(func(objc.ID, objc.SEL) objc.ID { return features }), "@@:") {
			t.Fatal("+_features was not added")
		}
	}
	return class, new(class), func() []string {
		var out []string
		for feature, key := range keys {
			if off[feature] {
				out = append(out, key)
			}
		}
		slices.Sort(out)
		return out
	}
}

func TestWebLockTurnsTheFeaturesOff(t *testing.T) {
	class, prefs, off := fake(t, fakeWebKit{keys: []string{"Other", "PeerConnectionEnabled", "LinkPreconnect"}})
	if err := lockPreferences(class, prefs); err != nil {
		t.Fatal(err)
	}
	if got, want := off(), []string{"LinkPreconnect", "PeerConnectionEnabled"}; !slices.Equal(got, want) {
		t.Errorf("off: %q, want %q", got, want)
	}
}

func TestWebLockFailsWhereWebKitDiffers(t *testing.T) {
	all := []string{"LinkPreconnect", "PeerConnectionEnabled"}
	for _, c := range []struct {
		name, want string
		fake       fakeWebKit
	}{
		{"no list of features", "_features", fakeWebKit{without: "_features", keys: all}},
		{"no setter", "_setEnabled:forFeature:", fakeWebKit{without: "_setEnabled:forFeature:", keys: all}},
		{"no getter", "_isEnabledForFeature:", fakeWebKit{without: "_isEnabledForFeature:", keys: all}},
		{"no preconnect feature", "LinkPreconnect", fakeWebKit{keys: all[1:]}},
		{"no WebRTC feature", "PeerConnectionEnabled", fakeWebKit{keys: all[:1]}},
		{"a setter that does nothing", "stays on", fakeWebKit{keys: all, stuck: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			class, prefs, _ := fake(t, c.fake)
			if err := lockPreferences(class, prefs); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%v, want an error about %s", err, c.want)
			}
		})
	}
}

// fakeStore is what a fake WKWebsiteDataStore does.
type fakeStore struct {
	// without is the selector it lacks.
	without string
	// persistent is a store on disk, and stuck one whose setter does nothing.
	persistent, stuck bool
}

// dataStore builds a fake data store and returns it, with what counts the
// proxies it was given.
func dataStore(t *testing.T, f fakeStore) (objc.ID, func() int) {
	t.Helper()
	if _, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
		t.Fatal(err)
	}
	var proxies objc.ID
	var methods []objc.MethodDef
	add := func(name string, fn any) {
		if f.without != name {
			methods = append(methods, objc.MethodDef{Cmd: selector(name), Fn: fn})
		}
	}
	add("isPersistent", func(objc.ID, objc.SEL) bool { return f.persistent })
	add("setProxyConfigurations:", func(_ objc.ID, _ objc.SEL, list objc.ID) {
		if !f.stuck {
			proxies = list.Send(selector("retain"))
		}
	})
	add("proxyConfigurations", func(objc.ID, objc.SEL) objc.ID { return proxies })
	store := objc.ID(fakeClass(t, methods)).Send(selector("new"))
	return store, func() int { return len(elements(proxies)) }
}

func TestDeadProxyIsPutOnAStoreOfItsOwn(t *testing.T) {
	store, proxies := dataStore(t, fakeStore{})
	if err := setDeadProxy(store); err != nil {
		t.Fatal(err)
	}
	if n := proxies(); n != 1 {
		t.Errorf("%d proxies, want one", n)
	}
}

func TestDeadProxyFailsWhereItCannotBeSet(t *testing.T) {
	for _, c := range []struct {
		name, want string
		fake       fakeStore
	}{
		{"a store on disk", "no data store of its own", fakeStore{persistent: true}},
		{"a store that does not say", "no data store of its own", fakeStore{without: "isPersistent"}},
		{"an older system", "setProxyConfigurations:", fakeStore{without: "setProxyConfigurations:"}},
		{"a setter that does nothing", "0 proxies", fakeStore{stuck: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			store, proxies := dataStore(t, c.fake)
			if err := setDeadProxy(store); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%v, want an error about %s", err, c.want)
			}
			if n := proxies(); n != 0 {
				t.Errorf("%d proxies were set", n)
			}
		})
	}
	if err := setDeadProxy(0); err == nil {
		t.Error("no store is accepted")
	}
}
