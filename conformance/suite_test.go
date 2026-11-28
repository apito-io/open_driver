package conformance

import "testing"

func TestProjectDriverConformance(t *testing.T) {
	for _, f := range EngineFactories() {
		f := f
		t.Run(f.Name, func(t *testing.T) { Run(t, f) })
	}
}
