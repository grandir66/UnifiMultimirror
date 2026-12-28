// Package finto è uno switch di prova via SSH: risponde ai comandi veri dei due dialetti.
package finto

import (
	"bufio"
	"cmp"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
)

// breve porta «TwoPointFiveGigabitEthernet8» a «tw8».
func breve(s string) string {
	return strings.NewReplacer("TwoPointFiveGigabitEthernet", "tw", "TenGigabitEthernet", "te", "GigabitEthernet", "gi").Replace(strings.TrimSpace(s))
}

// Switch tiene una sessione di mirror e risponde ai comandi veri dei due dialetti.
type Switch struct {
	sync.Mutex
	Enterprise bool
	Dest       string
	Src        []string
	Attiva     bool
	Perde      string // sorgente che lo switch accetta e poi non tiene
	Rifiuta    string // sorgente che lo switch rifiuta
	Intervalli bool   // scrive le sorgenti come intervallo
	Conf       string // running-config al posto di quella di prova
	Stato      string // idem per lo stato delle porte
	SenzaCLI   bool   // resta nella shell: nessun comando esiste
	ProMax     bool   // terza riga di comando: vedi promax.go
}

const provaEdge = `!System Description "USW-Pro-Aggregation, 7.1.26, Linux 4.4.153"
!System Software Version "7.1.26"
snmp-server sysname "SW-PROVA"
username "admin" password 5f4dcc3b5aa7 level 15 encrypted
snmp-server community "comunitafinta" ro
crypto pki import
MIIBpDCCAUqgAwIBAgIUCertificatoFinto
vlan database
vlan 2,4-7
exit
interface 0/3
description 'SFP_ 3 - MONITOR'
vlan tagging 2,4-7
exit
interface 0/8
description 'verso Magazzino'
vlan pvid 20
exit
interface 0/9
shutdown
exit
interface 0/31
addport 3/1
exit
interface lag 1
description 'gruppo'
exit
`

const statoEdge = `Port  Name  State Mode Status Type Flow
--------- ---- ---- ---- ---- ---- ----
0/3   SFP_ 3 - MONITOR   Up    Auto D   10G Full  DAC   Inactive
0/8   verso Magazzino    Up    10G Full  10G Full  10GBase-SR  Inactive
0/12  Port 12            Up    Auto      1000 Full  Copper  Inactive
0/9                      Down  Auto D
0/31  SFP_ 31            Up    Auto D   25G Full  DAC   Inactive
`

const gruppiEdge = `Logical  Name Min State Trap Type Mbr Active
--------- ---- ---- ---- ---- ---- ---- ----
3/1  ch1  1  Up  Disabled  Dynamic  0/31  0/31
3/2  ch2  1  Down  Disabled  Static
`

const provaEnt = `hostname SW-ENT
interface TwoPointFiveGigabitEthernet8
 description "SENSORE"
 switchport general allowed vlan add 10,20 tagged
!
interface TenGigabitEthernet1
!
interface TenGigabitEthernet2
 description uplink
!
`

const statoEnt = `Port  Type  Duplex Speed Neg Flow State
tw8 2.5G-Copper Full 2500 Enabled Off Up Disabled
te1 10G-Fiber Full -- Enabled Off Down --
te2 10G-Fiber Full 10000 Enabled Off Up Disabled
`

// I vicini: su 0/8 uno switch che si annuncia in LLDP e in CDP, su 0/31 due apparati.
const lldpEdge = `LLDP Remote Device Summary

Local
Interface  RemID    Chassis ID            Port ID             System Name
---------  -------  --------------------  ------------------  ------------------
0/3
0/8        3        02:00:00:00:00:08     Port 49             SW-CORE-CON-UN-...
0/9
0/31       17       192.0.2.75            02:00:00:00:00:75   telefono
0/31       18       02:00:00:00:00:31     02:00:00:00:00:32
`

var lldpDettaglio = map[string]string{
	"0/8": `LLDP Remote Device Detail

Local Interface: 0/8

Remote Identifier: 3
Chassis ID Subtype: MAC Address
Chassis ID: 02:00:00:00:00:08
Port ID Subtype: Local
Port ID: Port 49
System Name: SW-CORE-CON-UN-NOME-LUNGO
System Description: USW-Pro-48-PoE, 7.6.11
Port Description: SFP+ 1
System Capabilities Supported: bridge, router
System Capabilities Enabled: bridge
Management Address:
  Type: IPv4
  Address: 192.0.2.8
Time to Live: 114 seconds
`,
	"0/31": `LLDP Remote Device Detail

Local Interface: 0/31

Remote Identifier: 17
Chassis ID Subtype: Network Address
Chassis ID: 192.0.2.75
Port ID Subtype: MAC Address
Port ID: 02:00:00:00:00:75
System Name: telefono
System Description:
Port Description: LAN

Remote Identifier: 18
Chassis ID Subtype: MAC Address
Chassis ID: 02:00:00:00:00:31
Port ID Subtype: MAC Address
Port ID: 02:00:00:00:00:32
System Name:
Port Description:
`}

const isdpEdge = `
Device ID                                      SW-CORE-CON-UN-NOME-LUNGO
Address(es):
     IP Address:                               192.0.2.8
Capability                                     Switch IGMP
Platform                                       USW-Pro-48-PoE
Interface                                      0/8
Port ID                                        Port 49
Holdtime                                       131
Advertisement Version                          2
Entry last changed time                        0 days 00:01:59
Version:                                       7.6.11
`

const macEdge = `VLAN ID  MAC Address         Interface              IfIndex  Status
-------  ------------------  ---------------------  -------  ------------
1        02:00:00:00:00:08   0/8                    8        Learned
20       02:00:00:00:00:4D   3/1                    54       Learned
1        02:00:00:00:00:FF   5/1                    49       Management
`

const lldpEnt = `System capability legend:
B - Bridge; R - Router; W - Wlan Access Point; T - telephone;

  Port       Device ID          Port ID        System Name    Capabilities  TTL
--------- ----------------- ----------------- --------------- ------------ -----
te2       02:00:00:00:00:08 Port 50           SW-CORE-CON-UN- B, R          95
                                              NOME-LUNGO
`

func (f *Switch) rispondi(c string) string {
	f.Lock()
	defer f.Unlock()
	if f.SenzaCLI && c != "" {
		nome, _, _ := strings.Cut(c, " ")
		return "-ash: " + nome + ": not found"
	}
	if x, ok := strings.CutPrefix(c, "monitor session 1 source interface "); ok {
		x = breve(strings.TrimSuffix(x, " both"))
		if x == f.Rifiuta {
			return "% Invalid input detected at '^' marker."
		}
		if x != f.Perde {
			f.Src = append(f.Src, x)
		}
		return ""
	}
	if x, ok := strings.CutPrefix(c, "no monitor session 1 source interface "); ok {
		f.Src = slices.DeleteFunc(f.Src, func(s string) bool { return s == breve(x) })
		return ""
	}
	if x, ok := strings.CutPrefix(c, "monitor session 1 destination interface "); ok {
		f.Dest = breve(strings.TrimSuffix(x, " network"))
		return ""
	}
	if x, ok := strings.CutPrefix(c, "show lldp remote-device detail "); ok {
		return lldpDettaglio[x]
	}
	if f.ProMax {
		return f.rispondiProMax(c)
	}
	switch c {
	case "show lldp remote-device all", "show isdp neighbors detail", "show mac-addr-table":
		if f.Enterprise {
			return "% Unrecognized command"
		}
		return map[string]string{"show lldp remote-device all": lldpEdge, "show isdp neighbors detail": isdpEdge, "show mac-addr-table": macEdge}[c]
	case "show lldp neighbors":
		if f.Enterprise {
			return lldpEnt
		}
		return "                ^\n% Invalid input detected at '^' marker."
	case "show cdp neighbors":
		return "% Unrecognized command"
	case "no monitor session 1":
		if f.Enterprise {
			return "% Incomplete command."
		}
		if f.Dest == "" {
			return "Error! Session does not exist."
		}
		f.Dest, f.Src, f.Attiva = "", nil, false
	case "no monitor session 1 destination":
		f.Dest = ""
	case "monitor session 1 mode":
		f.Attiva = true
	case "show running-config":
		if f.Enterprise {
			return provaEnt
		}
		t := cmp.Or(f.Conf, provaEdge)
		if f.Dest != "" {
			t += "monitor session 1 destination interface " + f.Dest + "\n"
		}
		if f.Intervalli {
			t += "monitor session 1 source interface 0/8-0/9\n"
		} else {
			for _, s := range f.Src {
				t += "monitor session 1 source interface " + s + "\n"
			}
		}
		if f.Attiva {
			t += "monitor session 1 mode\n"
		}
		return t
	case "show interfaces status all":
		return cmp.Or(f.Stato, statoEdge)
	case "show interface status":
		return statoEnt
	case "show port-channel brief":
		return gruppiEdge
	case "show monitor session 1":
		if f.Dest == "" && f.Src == nil {
			return ""
		}
		t := "Session 1:\n     Type: SPAN\n     Destination: " + f.Dest + ", network port\n"
		for _, s := range f.Src {
			t += "     Source: port " + s + ", both\n"
		}
		return t
	}
	return ""
}

// Avvia lo mette in ascolto e ne dà l'indirizzo. La password è «giusta».
func (f *Switch) Avvia() (string, func()) {
	_, k, _ := ed25519.GenerateKey(rand.Reader)
	firma, _ := ssh.NewSignerFromKey(k)
	conf := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		if string(p) == "giusta" {
			return nil, nil
		}
		return nil, errors.New("no")
	}}
	conf.AddHostKey(firma)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go f.servi(c, conf)
		}
	}()
	return l.Addr().String(), func() { l.Close() }
}

func (f *Switch) servi(c net.Conn, conf *ssh.ServerConfig) {
	_, canali, rich, err := ssh.NewServerConn(c, conf)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(rich)
	for n := range canali {
		ch, rr, _ := n.Accept()
		go func() {
			for r := range rr {
				r.Reply(true, nil)
			}
		}()
		go f.riga(ch)
	}
}

func (f *Switch) riga(ch ssh.Channel) {
	defer ch.Close()
	prompt := "SW-PROVA# "
	fmt.Fprint(ch, "\r\n\x1b[1mBusyBox\x1b[0m\r\n"+prompt)
	in := bufio.NewReader(ch)
	intero := false
	for {
		c, err := in.ReadString('\n')
		if err != nil {
			return
		}
		c = strings.TrimSpace(c)
		if f.ProMax {
			intero = intero || c == "terminal length 0"
			switch c {
			case shellPorte, shellMAC, "info":
				intero = true // la shell non divide in pagine
			case "cli":
				intero = false
			}
		}
		switch c {
		case "cli":
			if !f.Enterprise && !f.SenzaCLI && !f.ProMax {
				prompt = "(UBNT) >"
			}
		case "enable":
			if !f.Enterprise && !f.SenzaCLI && !f.ProMax {
				prompt = "(UBNT) #"
			}
		case "configure":
			if prompt = "(UBNT) (Config)#"; f.Enterprise {
				prompt = "SW-ENT(config)# "
			} else if f.ProMax {
				prompt = "SW-MAX(config)# "
			}
		case "exit", "end":
			if prompt = "(UBNT) #"; f.Enterprise {
				prompt = "SW-ENT# "
			} else if f.ProMax {
				prompt = "SW-MAX# "
			}
		}
		fmt.Fprint(ch, c+"\r\n")
		righe := strings.Split(strings.TrimSuffix(f.rispondi(c), "\n"), "\n")
		for i, r := range righe {
			if r == "" && len(righe) == 1 {
				break
			}
			fmt.Fprint(ch, r+"\r\n")
			if i%10 == 9 && i < len(righe)-1 && !intero { // fine pagina: aspetta lo spazio
				avviso := "--More-- or (q)uit"
				if f.Enterprise {
					avviso = "More: <space>,  Quit: q or CTRL+Z, One line: <return> "
				}
				fmt.Fprint(ch, avviso)
				if b, _ := in.ReadByte(); b != ' ' || f.ProMax { // il Pro Max resta fermo
					return
				}
				fmt.Fprint(ch, "\r"+strings.Repeat(" ", len(avviso))+"\r")
			}
		}
		fmt.Fprint(ch, prompt)
	}
}
