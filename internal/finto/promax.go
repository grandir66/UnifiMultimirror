package finto

import (
	"cmp"
	"slices"
	"strings"
)

const (
	shellPorte = "swctrl port show"
	shellMAC   = "swctrl mac show"
)

// Le risposte hanno la forma di quelle di uno USW-Pro-Max-48-PoE vero (28/12/2026), con nomi e indirizzi inventati.
const infoProMax = `
Model:       USW-Pro-Max-48-PoE
Version:     7.6.11
MAC Address: 02:00:00:00:00:01
Hostname:    SW-MAX
`

const porteProMax = `                         Packets                  Bytes
Port  Link  Rate    Receive   Transmit     Receive     Transmit   state    STP     1x Ctrl Mode  1x Status    Anomaly      LAG
----  ---- ------ ---------- ---------- ------------ ------------ ----- ---------- ------------ ------------ ------------ --------
   1  U/U    100F  934313291  279272501 1288958084540  21623889059     J forwarding unknown      disabled     0x0
   2  U/D      0H  852229962 1228295536 578173022988 837784900688     J disabled   unknown                   0x0
   3  D/D      0H          0          0            0            0     J disabled   unknown                   0x0
   4  U/U   2500F  719360947  745928901 427019096844 861441697251     J forwarding unknown      disabled     0x0
AU 5  U/U  10000F 3780275870 1219763030 1873120393376 4661001504959  N  J forwarding unknown      disabled     0x0          1(U)
AU 6  U/U  10000F 2669167776 1573410584 1062563959024 8679883255347  N  J forwarding unknown      disabled     0x0          1(U)
   7  U/D      0H          0          0            0            0  N  J disabled   unknown                   0x0
`

const macProMax = `port vlan mac-address       ip-address      hostname          uptime     age wireless-type
---- ---- ----------------- --------------- ---------------- ------- ------- -------------
   1    4 02:00:00:00:00:21 192.0.2.21                       2264846       0
   4    1 02:00:00:00:00:4d                                      336     336
`

const provaProMax = `! System Description: Unifi Switch UBNT-USPM48P Switch
! System Name: SW-MAX
!
username "admin" secret encrypted 5f4dcc3b5aa7
vlan 2-5,70
!
interface lag1
 switchport mode hybrid
 switchport hybrid allowed vlan add 2-5,70 tagged
!
interface gi1
 switchport mode hybrid
 switchport hybrid pvid 70
 switchport hybrid allowed vlan add 70 untagged
 switchport forbidden vlan add 1-5
 description "Port 1"
!
interface gi2
 description "Port 2"
!
interface gi3
 shutdown
!
interface tw1
 switchport mode hybrid
 switchport hybrid pvid 5
 switchport hybrid allowed vlan add 2-4,70 tagged
 description "ufficio"
!
interface te1
 lag 1 mode active
 description "SFP_ 1"
!
interface te2
 lag 1 mode active
!
interface te3
!
`

const lldpMax = `
 Port |   Device ID       |     Port ID      |      SysName      |  Capabilities  |  TTL
 ---- + ----------------- + ---------------- + ----------------- + -------------- + -----
  gi1 |        192.0.2.21 |02:00:00:00:00:21 |          telefono |      Telephone |   169
  tw1 |         PC-PROVA  |02:00:00:00:00:22 |                   |                |  3516
  te1 | 02:00:00:00:00:43 |           Port 5 |         SW-CORE   | Bridge, Router |   105
`

func (f *Switch) rispondiProMax(c string) string {
	if x, ok := strings.CutPrefix(c, "mirror session 1 destination interface "); ok {
		f.Dest = x
		return ""
	}
	if x, ok := strings.CutPrefix(c, "mirror session 1 source interfaces "); ok {
		if f.Rifiuta != "" {
			return "Unknown command"
		}
		f.Src = strings.Split(strings.TrimSuffix(x, " both"), ",")
		return ""
	}
	switch c {
	case "info":
		return infoProMax
	case shellPorte:
		return porteProMax
	case shellMAC:
		return macProMax
	case "show running-config":
		return cmp.Or(f.Conf, provaProMax)
	case "show lldp neighbor":
		return lldpMax
	case "no mirror session 1":
		f.Dest, f.Src = "", nil
		return ""
	case "show mirror":
		una := "Mirrored source   : Not Config\nDestination port  : Not Config\n\n\n"
		prima := una
		if f.Dest != "" {
			tx := f.Src
			if f.Perde != "" { // tiene solo i pacchetti in entrata
				tx = slices.DeleteFunc(slices.Clone(tx), func(s string) bool { return s == f.Perde })
			}
			prima = "Source RX Port    : " + strings.Join(f.Src, ",") + "\nSource TX Port    : " + strings.Join(tx, ",") + "\nDestination port  : " + f.Dest + "\nIngress State     : disabled\n\n\n"
		}
		return "\nSession 1 Configuration\n" + prima + "Session 2 Configuration\n" + una
	case "", "cli", "configure", "exit", "terminal length 0":
		return ""
	}
	return "Unknown command"
}
