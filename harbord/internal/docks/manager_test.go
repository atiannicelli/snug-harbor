package docks

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/atiannicelli/snug-harbor/harbord/internal/model"
	"github.com/atiannicelli/snug-harbor/harbord/internal/store"
)

func TestManager(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "r.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	disc := &DevDiscoverer{Dirs: []string{a, b}, Capacity: 1000e9, Free: 500e9}
	m := NewManager(disc, db, nil, nil, func(id string) (int64, int) { return 7, 1 }, func() (float64, int64) { return 10, 20e9 })
	if err := m.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	vs := m.List()
	if len(vs) != 2 {
		t.Fatalf("got %d docks", len(vs))
	}
	if !vs[0].Primary || vs[0].Kind != "internal" || !vs[0].HoldsModels || vs[1].Primary {
		t.Fatalf("defaults: %+v", vs)
	}
	if vs[0].ReserveBytes != 100e9 || vs[0].EntryCount != 1 || vs[0].StoresUsedBytes != 7 {
		t.Fatalf("view: %+v", vs[0])
	}
	if _, err := m.Release(ctx, vs[1].ID); err == nil {
		t.Fatal("released a dock with entries")
	}
	if _, err := m.SetPrimary(ctx, vs[1].ID); err != nil {
		t.Fatal(err)
	}
	if m.Primary() != vs[1].ID {
		t.Fatal("primary not moved")
	}
	o := int64(5e9)
	v, err := m.SetReserveOverride(ctx, vs[1].ID, &o)
	if err != nil || v.ReserveBytes != 5e9 {
		t.Fatalf("override: %v %+v", err, v)
	}

	// A fresh manager remembers the records; an unmounted dock stays listed as offline.
	m2 := NewManager(&DevDiscoverer{Dirs: []string{b}}, db, nil, nil, nil, nil)
	if err := m2.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m2.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	vs2 := m2.List()
	if len(vs2) != 2 || vs2[1].State != "offline" || vs2[1].MountPoint != nil || m2.Primary() != vs[1].ID {
		t.Fatalf("reload: %+v", vs2)
	}
	if m2.Online(vs[0].ID) {
		t.Fatal("unmounted dock reported online")
	}
}

func TestUsageOfEntries(t *testing.T) {
	n := func(v int64) *int64 { return &v }
	entries := []model.StoreEntry{
		{ID: "a", DockID: "d1", Bytes: n(100)},
		{ID: "b", DockID: "d1", Bytes: n(50)},
		{ID: "c", DockID: "d1"}, // no recorded size yet: counted, adds no bytes
		{ID: "d", DockID: "d2", Bytes: n(7)},
	}
	for _, tc := range []struct {
		dock  string
		bytes int64
		count int
	}{{"d1", 150, 3}, {"d2", 7, 1}, {"nowhere", 0, 0}} {
		if b, c := UsageOfEntries(entries, tc.dock); b != tc.bytes || c != tc.count {
			t.Errorf("%s = %d bytes, %d entries, want %d and %d", tc.dock, b, c, tc.bytes, tc.count)
		}
	}
	if b, c := UsageOfEntries(nil, "d1"); b != 0 || c != 0 {
		t.Errorf("an empty store list = %d, %d", b, c)
	}
}

func TestUpdateInventory(t *testing.T) {
	root := t.TempDir()
	if err := UpdateInventory(root, func(m *Inventory) error {
		m.Entries["s1"] = InventoryEntry{StoreID: "s1", Bytes: 3}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	m, err := ReadInventory(root)
	if err != nil || m.Entries["s1"].Bytes != 3 || m.DockID == "" {
		t.Fatalf("%v %+v", err, m)
	}
}

type fakeDiscoverer struct{ infos []Info }

func (f *fakeDiscoverer) Discover(context.Context) ([]Info, error) { return f.infos, nil }

// macOS mounts the internal Recovery volume now and then (during an update, or in Disk Utility). It is an internal,
// unadopted volume, which Snug Harbor used to remember for good and list as an offline drive.
func TestRefreshForgetsAnInternalVolumeThatWasOnlyMountedOnce(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "r.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	data := Info{ID: "data", Name: "Macintosh HD", MountPoint: "/", Root: filepath.Join(dir, "data"), Internal: true, Filesystem: "apfs", Capacity: 1000, Free: 500, Adopted: true, Solid: true}
	recovery := Info{ID: "recovery", Name: "Recovery", MountPoint: "/Volumes/Recovery", Root: filepath.Join(dir, "rec"), Internal: true, Filesystem: "apfs", Capacity: 1000, Free: 0, ReadOnly: true}
	disc := &fakeDiscoverer{infos: []Info{data, recovery}}
	m := NewManager(disc, db, nil, nil, nil, nil)
	if err := m.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	disc.infos = []Info{data} // unmounted again
	if err := m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if vs := m.List(); len(vs) != 1 || vs[0].ID != "data" {
		t.Fatalf("the unmounted Recovery volume is still listed: %+v", vs)
	}
	// And it isn't kept in the database to come back after a restart.
	m2 := NewManager(disc, db, nil, nil, nil, nil)
	if err := m2.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m2.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if vs := m2.List(); len(vs) != 1 {
		t.Fatalf("after a restart: %+v", vs)
	}
}

// Only drives Snug Harbor uses, or could use, are listed.
func TestListLeavesOutDrivesThatCantBeUsed(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "r.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	info := func(id string, adopted, readonly bool) Info {
		return Info{ID: id, Name: id, MountPoint: "/Volumes/" + id, Root: filepath.Join(dir, id), Filesystem: "apfs", Capacity: 1000, Free: 500, Adopted: adopted, ReadOnly: readonly}
	}
	disc := &fakeDiscoverer{infos: []Info{
		info("usable", false, false),   // mounted and writable: it could be adopted
		info("adopted", true, false),   // in use
		info("adopted-ro", true, true), // in use, but read-only: shown, with its problem
		info("installer", false, true), // a mounted disk image: nothing to do with it
	}}
	m := NewManager(disc, db, nil, nil, nil, nil)
	if err := m.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	names := func() map[string]bool {
		out := map[string]bool{}
		for _, v := range m.List() {
			out[v.ID] = true
		}
		return out
	}
	got := names()
	if !got["usable"] || !got["adopted"] || !got["adopted-ro"] || got["installer"] {
		t.Fatalf("listed: %v", got)
	}
	// An adopted drive that is unplugged is still listed, since its items are offline with it.
	disc.infos = []Info{info("usable", false, false)}
	if err := m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	got = names()
	if !got["adopted"] || !got["adopted-ro"] || !got["usable"] {
		t.Fatalf("an adopted drive vanished when it went offline: %v", got)
	}
	// Usable is the rule itself.
	for _, tc := range []struct {
		d    model.Dock
		want bool
	}{
		{model.Dock{State: "online"}, true},
		{model.Dock{State: "offline"}, false},
		{model.Dock{State: "readonly"}, false},
		{model.Dock{State: "offline", Adopted: true}, true},
		{model.Dock{State: "readonly", Adopted: true}, true},
	} {
		if Usable(tc.d) != tc.want {
			t.Errorf("Usable(%s, adopted=%v) = %v", tc.d.State, tc.d.Adopted, !tc.want)
		}
	}
}

func TestRefreshDropsStaleUnadoptedDocks(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "r.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	real := Info{ID: "real", Name: "Macintosh HD", MountPoint: "/", Root: filepath.Join(dir, "real"), Internal: true, Filesystem: "apfs", Capacity: 1000, Free: 500, Adopted: true, Solid: true}
	phantom := Info{ID: "phantom", Name: "Snug Harbor", MountPoint: "/Volumes/SnugHarbor", Root: filepath.Join(dir, "phantom"), Filesystem: "hfs", Capacity: 145e6, Free: 10e6}
	disc := &fakeDiscoverer{infos: []Info{real, phantom}}
	m := NewManager(disc, db, nil, nil, nil, nil)
	if err := m.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if len(m.List()) != 2 {
		t.Fatalf("got %d docks", len(m.List()))
	}
	// The phantom disk disappears before it was ever adopted (e.g. container runtime disk image).
	disc.infos = []Info{real}
	if err := m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	vs := m.List()
	if len(vs) != 1 || vs[0].ID != "real" {
		t.Fatalf("stale unadopted dock kept: %+v", vs)
	}
	// An adopted-but-offline dock is kept so it can come back.
	disc.infos = []Info{real, phantom}
	if err := m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := m.update(ctx, "phantom", func(r *Record) error { r.Adopted = true; return nil }); err != nil {
		t.Fatal(err)
	}
	disc.infos = []Info{real}
	if err := m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	vs = m.List()
	if len(vs) != 2 {
		t.Fatalf("adopted offline dock dropped: %+v", vs)
	}
	var found bool
	for _, v := range vs {
		if v.ID == "phantom" {
			found = v.State == "offline" && v.Adopted
		}
	}
	if !found {
		t.Fatalf("expected adopted offline dock: %+v", vs)
	}
}
