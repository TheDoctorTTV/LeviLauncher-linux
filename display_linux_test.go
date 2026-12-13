//go:build linux

package main

import (
	"reflect"
	"testing"
)

func TestSplitDisplayFlags(t *testing.T) {
	rest, backend, shm := splitDisplayFlags([]string{"levilauncher", "--wayland", "--debug", "--x11", "--shm", "--launch=1.21"})
	if want := []string{"levilauncher", "--debug", "--launch=1.21"}; !reflect.DeepEqual(rest, want) {
		t.Fatalf("rest = %q, want %q", rest, want)
	}
	if backend != "x11" || !shm {
		t.Fatalf("backend = %q, shm = %v; want x11, true", backend, shm)
	}

	// The program path is never taken for an option.
	rest, backend, _ = splitDisplayFlags([]string{"--wayland"})
	if !reflect.DeepEqual(rest, []string{"--wayland"}) || backend != "" {
		t.Fatalf("args[0] was read as an option: rest = %q, backend = %q", rest, backend)
	}
}

func TestDisplayEnv(t *testing.T) {
	wayland := map[string]string{"XDG_SESSION_TYPE": "wayland", "WAYLAND_DISPLAY": "wayland-1", "DISPLAY": ":0"}
	with := func(base map[string]string, kv ...string) map[string]string {
		m := map[string]string{}
		for k, v := range base {
			m[k] = v
		}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	gpu := func(backend string) map[string]string {
		return map[string]string{"GDK_BACKEND": backend, "WEBKIT_DISABLE_DMABUF_RENDERER": "0", "WEBKIT_FORCE_DMABUF_RENDERER": "1"}
	}

	for _, tc := range []struct {
		name    string
		initial map[string]string
		backend string
		shm     bool
		want    map[string]string
	}{
		{"wayland session", wayland, "", false, gpu("wayland,x11")},
		{"inherited x11 is ignored", with(wayland, "GDK_BACKEND", "x11"), "", false, gpu("wayland,x11")},
		{"x11 session", map[string]string{"XDG_SESSION_TYPE": "x11", "DISPLAY": ":0"}, "", false, gpu("x11")},
		{"wayland type without a display", map[string]string{"XDG_SESSION_TYPE": "wayland"}, "", false, gpu("wayland,x11")},
		{"--x11 on a wayland session uses shm (XWayland)", wayland, "x11", false,
			map[string]string{"GDK_BACKEND": "x11", "WEBKIT_DISABLE_DMABUF_RENDERER": "0", "WEBKIT_DMABUF_RENDERER_FORCE_SHM": "1"}},
		{"--x11 on an x11 session", map[string]string{"XDG_SESSION_TYPE": "x11", "DISPLAY": ":0"}, "x11", false, gpu("x11")},
		{"--wayland", map[string]string{"DISPLAY": ":0"}, "wayland", false, gpu("wayland")},
		{"user's renderer values are kept", with(wayland, "WEBKIT_DISABLE_DMABUF_RENDERER", "1", "WEBKIT_FORCE_DMABUF_RENDERER", "0"), "", false,
			map[string]string{"GDK_BACKEND": "wayland,x11"}},
		{"--shm", with(wayland, "WEBKIT_DISABLE_DMABUF_RENDERER", "1"), "", true,
			map[string]string{"GDK_BACKEND": "wayland,x11", "WEBKIT_DISABLE_DMABUF_RENDERER": "0", "WEBKIT_DMABUF_RENDERER_FORCE_SHM": "1"}},
		{"started by AppRun", with(wayland, "LEVI_APPRUN_FLAGS", ""), "", false, map[string]string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := displayEnv(tc.initial, tc.backend, tc.shm); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("displayEnv() = %v, want %v", got, tc.want)
			}
		})
	}
}
