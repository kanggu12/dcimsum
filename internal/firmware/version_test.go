package firmware

import (
	"slices"
	"testing"
)

// The forms are those makers write their versions in: the servers of Dell, HPE, Lenovo, Supermicro, Cisco, Intel and
// Gigabyte with their BMCs, switches, adapters, disks, RAID controllers and GPUs.
func TestCompare(t *testing.T) {
	for _, c := range []struct {
		older, newer string
	}{
		// Numbers count as numbers, not as letters.
		{"2.9", "2.14.1"},
		{"2.9.4", "2.14.1"},
		{"1.0.2", "1.10.2"},
		{"6.10.30.00", "7.00.00.171"},
		{"2.86.86.86", "3.0"},
		// A letter behind a number is a later edition of it.
		{"1.02", "1.02a"},
		{"1.02a", "1.02b"},
		{"1.02b", "1.03"},
		{"3.8a", "3.10"},
		{"01.73.12", "01.73.14"},
		{"4.1(3b)", "4.1(3c)"},
		{"4.1(3c)", "4.2(1a)"},
		{"17.9.4", "17.9.4a"},
		{"17.09.04a", "17.12.01"},
		{"v8.2.3c", "v8.2.3c1"},
		{"v8.2.3c1", "v8.2.3d2"},
		// A family in front, a version and the day it came out.
		{"U46 v1.62 (12/19/2023)", "U46 v2.10 (07/14/2024)"},
		{"U46 v2.10 (07/14/2024)", "U46 v2.10 (08/01/2024)"},
		{"U46 v2.9 (09/14/2024)", "U46 v2.10 (07/14/2024)"},
		{"P89 (05/06/2015)", "P89 v2.76 (10/21/2019)"},
		{"P89 (05/06/2015)", "P89 (10/21/2019)"},
		{"iLO 5 v2.72", "iLO 5 v2.81"},
		{"iLO 5 2.72", "iLO 5 v2.72.1"},
		{"2.60", "iLO 5 v2.72"},
		{"U30 v2.68 (07/14/2022)", "2.76"},
		{"2.68", "U30 v2.68.1 (07/14/2022)"},
		// The build in front of the version, and in the brackets of the firmware tables.
		{"-[IVE178D-3.10]-", "IVE180E-3.20"},
		{"U8E126I-3.21", "U8E134J-4.01"},
		{"ESX324K 4.31 2023-10-12", "ESX330N 5.10 2024-02-20"},
		{"CDI340V 3.10 2019-10-01", "CDI3A4G 9.10"},
		{"IVE178D-3.10", "IVE178E-3.10"},
		// The time it was built at the end, month first.
		{"C220M5.4.1.3c.0.0512210326", "C220M5.4.2.1a.0.0106220001"},
		{"C220M5.4.1.3c.0.1220200326", "C220M5.4.1.3c.0.0512210326"},
		{"SE5C620.86B.02.01.0013.121520200651", "SE5C620.86B.02.01.0015.032120220358"},
		{"SE5C620.86B.02.01.0015.121520200651", "SE5C620.86B.02.01.0015.032120220358"},
		// One word.
		{"R9", "R23"},
		{"F08", "F12"},
		{"A07", "A12"},
		// Switches.
		{"9.3(8)", "10.2(3)F"},
		{"7.0(3)I7(9)", "7.0(3)I7(10)"},
		{"7.0(3)I7(9)", "9.3(8)"},
		{"15.2(4)E10", "15.2(7)E4"},
		{"4.28.10M", "4.28.10.1M"},
		{"4.28.3M", "4.30.1F"},
		{"20.4R3.8", "20.4R3-S4.8"},
		{"20.4R3-S4.8", "20.4R3-S10.2"},
		{"20.4R3-S10.2", "21.2R1.10"},
		{"20.4R3", "20.4R3-S4"},
		{"3.9.3124", "3.10.4006"},
		{"WC.16.10.0009", "WC.16.11.0012"},
		{"FL.10.07.0010", "FL.10.10.1010"},
		{"7.1.070, Release 2609", "7.1.070, Release 2612P01"},
		{"10.1.9", "10.1.9-h3"},
		{"10.1.9-h3", "10.1.9-h10"},
		{"10.1.9-h10", "10.1.10"},
		{"v7.2.5,build1517,230606 (GA.F)", "v7.2.10,build1706,240918 (GA.M)"},
		{"8.10.0.7_87007", "8.10.0.12_90001"},
		{"3.6.11.5-47766", "4.2.0.5-50274"},
		{"1.4.0-rc2", "1.4.0"},
		{"1.4.0", "1.4.0-sp1"},
		// Adapters, controllers, GPUs and disks.
		{"28.39.2048", "28.39.3004"},
		{"20.31.1014", "20.43.1014"},
		{"24.21.0-0076", "51.23.0-4637"},
		{"25.5.9.0001", "25.5.10.0001"},
		{"92.00.45.00.03", "92.00.45.00.05"},
		{"96.00.5E.00.01", "96.00.89.00.01"},
		{"96.00.89.00.01", "96.00.A1.00.01"},
		{"GDC5602Q", "GDC7202Q"},
		{"XCV10100", "XCV10132"},
		{"82.00A82", "83.00A83"},
		{"E2MU110", "E2MU200"},
		{"SN04", "SN06"},
		{"0105", "0106"},
	} {
		if got, ok := Compare(c.older, c.newer); got >= 0 || !ok {
			t.Errorf("Compare(%q, %q) = %d %v, want older", c.older, c.newer, got, ok)
		}
		if got, ok := Compare(c.newer, c.older); got <= 0 || !ok {
			t.Errorf("Compare(%q, %q) = %d %v, want newer", c.newer, c.older, got, ok)
		}
		if Meets(Least, c.newer, c.older) || !Meets(Least, c.older, c.newer) {
			t.Errorf("at least %q and %q: %v %v", c.older, c.newer, Meets(Least, c.newer, c.older), Meets(Least, c.older, c.newer))
		}
		if Meets(Exact, c.newer, c.older) || Meets(Exact, c.older, c.newer) {
			t.Errorf("%q passes for %q", c.older, c.newer)
		}
	}
}

// The same version in the words of two ways to ask for it.
func TestSameVersion(t *testing.T) {
	for _, c := range [][2]string{
		{"2.14.1", "2.14.1"},
		{" 2.14.1 ", "2.14.1"},
		{"v7.1.2", "7.1.2"},
		{"V1.2", "1.2"},
		{"1.2", "1.2.0"},
		{"01.73.12", "1.73.12"},
		{"17.09.04a", "17.9.4a"},
		{"iLO 5 v2.72", "ilo 5 2.72"},
		// A number alone, as the site of the maker has it and SSH reads it, beside one with its family.
		{"2.72", "iLO 5 v2.72"},
		{"2.68", "U30 v2.68 (07/14/2022)"},
		{"v2.68", "U30 v2.68 (07/14/2022)"},
		{"3.10", "IVE178D-3.10"},
		{"3.10", "ESX330N 3.10 2024-02-20"},
		{"U46 v2.10 (07/14/2024)", "U46 v2.10"},
		{"U46 v2.10 (07/14/2024)", "U46 (07/14/2024)"},
		{"-[IVE178D-3.10]-", "IVE178D-3.10"},
		{"CDI3A4G 9.10", "CDI3A4G-9.10"},
		{"gdc5602q", "GDC5602Q"},
		{"96.00.5e.00.01", "96.00.5E.00.01"},
	} {
		if got, ok := Compare(c[0], c[1]); got != 0 || !ok {
			t.Errorf("Compare(%q, %q) = %d %v, want the same", c[0], c[1], got, ok)
		}
		for _, rule := range []string{Exact, Least} {
			if !Meets(rule, c[0], c[1]) || !Meets(rule, c[1], c[0]) {
				t.Errorf("%q does not pass for %q by %s", c[0], c[1], rule)
			}
		}
	}
}

// What cannot be told to be older or newer is never taken for good enough.
func TestNotComparable(t *testing.T) {
	for _, c := range [][2]string{
		// Another family is firmware of another machine.
		{"U46 v2.10 (07/14/2024)", "U30 v2.68 (07/14/2022)"},
		{"U46", "U46 v2.10 (07/14/2024)"},
		{"IVE178D-3.10", "U8E126I-3.21"},
		{"iLO 4 v2.82", "iLO 5 v2.72"},
		{"WC.16.11.0012", "KB.16.11.0014"},
		{"C220M5.4.1.3c.0.0512210326", "C240M5.4.2.1a.0.0106220001"},
		{"SE5C620.86B.02.01.0015.032120220358", "SE5C741.86B.01.01.0004.031020230104"},
		// Trains of releases beside each other.
		{"15.2(7)E4", "15.2(7)M4"},
		{"7.0(3)I7(9)", "7.0(3)F3(5)"},
		{"20.4R3.8", "20.4X75.1"},
		// Codes whose places do not match.
		{"GDC5602Q", "EDB5502Q"},
		{"HXT7904Q", "HXT7A04Q"},
		{"DL63", "DL6P"},
		{"9CV10490", "ACV10340"},
		{"R23", "F08"},
		{"0105", "010A"},
		{"SE5C620.86B.0D.01.0395.022720191340", "SE5C620.86B.02.01.0013.121520200651"},
		// Words.
		{"2.14.1", "beta"},
		{"2.14.1", "2.14.x"},
		{"2.14.1-custom", "2.14.1"},
		{"", "2.14.1"},
		{"2.14.1", ""},
	} {
		if got, ok := Compare(c[0], c[1]); ok {
			t.Errorf("Compare(%q, %q) = %d, want that they are not compared", c[0], c[1], got)
		}
		for _, rule := range []string{Exact, Least} {
			if Meets(rule, c[0], c[1]) || Meets(rule, c[1], c[0]) {
				t.Errorf("%q and %q pass for each other by %s", c[0], c[1], rule)
			}
		}
	}
}

func TestSort(t *testing.T) {
	for _, c := range []struct{ in, want []string }{
		{[]string{"2.14.1", "2.9.4", "2.10.2"}, []string{"2.9.4", "2.10.2", "2.14.1"}},
		// Two families stand one behind the other, each in its own order.
		{[]string{"U46 v2.10 (07/14/2024)", "U30 v2.68 (07/14/2022)", "U46 v1.62 (12/19/2023)", "U30 v1.46 (10/02/2018)"},
			[]string{"U30 v1.46 (10/02/2018)", "U30 v2.68 (07/14/2022)", "U46 v1.62 (12/19/2023)", "U46 v2.10 (07/14/2024)"}},
		{[]string{"GDC7202Q", "EDB5502Q", "GDC5602Q"}, []string{"EDB5502Q", "GDC5602Q", "GDC7202Q"}},
	} {
		got := slices.Clone(c.in)
		Sort(got, func(s string) string { return s })
		if !slices.Equal(got, c.want) {
			t.Errorf("%q", got)
		}
		// The order they come in makes no difference.
		slices.Reverse(got)
		Sort(got, func(s string) string { return s })
		if !slices.Equal(got, c.want) {
			t.Errorf("turned round: %q", got)
		}
	}
}

func TestTold(t *testing.T) {
	for _, v := range []string{"2.14.1", "U46", "0105", "A", "0.1"} {
		if !Told(v) {
			t.Errorf("%q is a version", v)
		}
	}
	for _, v := range []string{"", "  ", "N/A", "[N/A]", "None", "unknown", "00.00.00.00", "0.0", "0", "Not Specified", "To Be Filled By O.E.M.", "--"} {
		if Told(v) {
			t.Errorf("%q is no version", v)
		}
	}
}

// Whatever a device answers, the order is one: turned round it is the other way, and a version is itself.
func FuzzCompare(f *testing.F) {
	for _, s := range []string{"2.14.1", "U46 v2.10 (07/14/2024)", "-[IVE178D-3.10]-", "20.4R3-S4.8", "0D.1", "C220M5.4.1.3c.0.0512210326", "7.0(3)I7(9)", "96.00.5E.00.01"} {
		f.Add(s, "1.02a")
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		x, ok := Compare(a, b)
		y, ok2 := Compare(b, a)
		if ok != ok2 || x != -y || x < -1 || x > 1 {
			t.Fatalf("Compare(%q, %q) = %d %v, and turned round %d %v", a, b, x, ok, y, ok2)
		}
		if Tidy(a) != "" {
			if x, ok := Compare(a, a); x != 0 || !ok {
				t.Fatalf("%q is not itself", a)
			}
		}
	})
}
