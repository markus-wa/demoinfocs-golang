package demoinfocs_test

import (
	"bytes"
	"os"
	"testing"

	demoinfocs "github.com/markus-wa/demoinfocs-golang/v6/pkg/demoinfocs"
)

func spikeDemos(b *testing.B) map[string][]byte {
	b.Helper()

	paths := map[string]string{"s2": s2DemPath}
	if pgl := os.Getenv("SPIKE_PGL_DEMO"); pgl != "" {
		paths["pgl"] = pgl
	}

	out := map[string][]byte{}

	for name, path := range paths {
		d, err := os.ReadFile(path)
		if err != nil {
			b.Fatal(err)
		}

		out[name] = d
	}

	return out
}

func BenchmarkSpike889(b *testing.B) {
	for name, d := range spikeDemos(b) {
		b.Run(name+"/ParseNextFrame", func(b *testing.B) {
			b.ReportAllocs()

			for i := 0; i < b.N; i++ {
				p := demoinfocs.NewParser(bytes.NewReader(d))

				frames := 0

				for {
					more, err := p.ParseNextFrame()
					if err != nil {
						b.Fatal(err)
					}

					frames++

					if !more {
						break
					}
				}

				b.ReportMetric(float64(frames), "frames/op")
			}
		})

		b.Run(name+"/ParseToEnd", func(b *testing.B) {
			b.ReportAllocs()

			for i := 0; i < b.N; i++ {
				p := demoinfocs.NewParser(bytes.NewReader(d))

				err := p.ParseToEnd(b.Context())
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
