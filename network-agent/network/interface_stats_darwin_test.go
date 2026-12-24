package network

import "testing"

func TestDarwinCounters(t *testing.T) {
	stats := parseStats(`Name Mtu Network Address Ipkts Ierrs Ibytes Opkts Oerrs Obytes Coll
en0 1500 <Link#1> 00:11:22:33:44:55 1 2 3 4 5 6 0
lo0 16000 <Link#2> 100 0 1000 99 0 900 0
en3 1500 <Link#3> 00:11:22:33:44:55 - 0 0 0 0 0 0`)
	if len(stats) != 2 || stats["en0"].TXBytes != 6 || stats["lo0"].RXBytes != 1000 || stats["en3"].CountersValid {
		t.Fatal(stats)
	}
}
