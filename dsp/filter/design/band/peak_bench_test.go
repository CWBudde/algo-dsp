package band

import "testing"

func BenchmarkDesignPeak(b *testing.B) {
	for _, family := range allFamilies {
		for _, order := range []int{1, 4, 12} {
			s := peakSpec(family, order, 12)

			b.Run(family.String()+"/N"+string(rune('0'+order/10))+string(rune('0'+order%10)), func(b *testing.B) {
				b.ReportAllocs()

				for range b.N {
					if _, err := DesignPeak(s); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
