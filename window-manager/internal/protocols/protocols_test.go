package protocols

import "testing"

func TestDescribed(t *testing.T) {
	for name, i := range ours {
		for _, m := range append(i.Requests, i.Events...) {
			for _, a := range m.Args {
				if a.Interface != "" && Named(a.Interface) == nil {
					t.Errorf("%s.%s: nobody describes %s", name, m.Name, a.Interface)
				}
			}
		}
	}
	if Named("wl_surface") == nil || Named("nothing") != nil || len(ours) < 20 {
		t.Error(len(ours))
	}
}
