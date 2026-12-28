package motore

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// provati sono i modelli su cui «Applica» è riuscito su uno switch vero, col traffico visto arrivare.
var provati = []string{"USW-Pro-Aggregation", "USW-Pro-48-PoE"}

// ErrModello: su questo modello non si è mai scritto. Un modello sconosciuto viene letto come EdgeSwitch,
// quindi la prima scrittura la conferma una persona.
var ErrModello = errors.New("modello mai provato")

// Provato dice se su questo modello si è già scritto.
func (s *Stato) Provato() bool {
	return slices.ContainsFunc(provati, func(m string) bool { return strings.EqualFold(m, strings.TrimSpace(s.Modello)) })
}

// comandiRapporto leggono e basta. Mai «?»: sull'Enterprise eseguirebbe il comando.
var comandiRapporto = []string{
	// la shell di partenza, prima della riga di comando
	shellInfo, "which cli swctrl telnet", "swctrl", shellPorte, "swctrl lldp show", shellMAC,
	"cli", "enable", "show version",
	"show interfaces status all", "show interface status", "show port-channel brief", "show monitor session 1",
	"show lldp neighbors", "show cdp neighbors", "show lldp remote-device all", "show isdp neighbors detail",
	"terminal length 0", "show mirror", "show lag", "show lldp neighbor", "show vlan",
	confLetta, // per ultima: se s'interrompe non si va avanti
}

const (
	confLetta = "show running-config"
	nascosta  = "‹riga nascosta›"
)

var (
	reSegreto = regexp.MustCompile(`(?i)passw|passphrase|secret|communit|key|token|psk|encrypt|certif|private|auth|hash|radius|tacacs|username|snmp-server (?:user|group|host|view)`)
	// Della configurazione passano solo le righe che servono: ciò che non si riconosce resta nascosto.
	reConfUtile = regexp.MustCompile(`^(?:!|exit$|end$|configure$|(?:no )?shutdown$|(?:interface|description|name|vlan|addport|port-channel|channel-group|lag|speed|duplex|switchport|monitor|mtu|poe|spanning-tree|lldp|mirror|interfaces|hostname|snmp-server sysname|media-type)\b)`)
	reNonCapito = regexp.MustCompile(`(?i)^(?:\^$|% ?(?:invalid|incomplete|unrecognized|ambiguous))|: not found$`)
	reParola    = regexp.MustCompile(`^((?:no )?[a-z][a-z-]{1,19}) `)
)

// nascondi toglie dal testo ciò che può essere un segreto.
func nascondi(comando, testo, password string) string {
	righe := strings.Split(testo, "\n")
	for i, r := range righe {
		t := strings.TrimSpace(r)
		// la prima riga è l'eco del comando, l'ultima il prompt
		bordo := i == 0 && strings.HasSuffix(t, comando) || i == len(righe)-1 && rePrompt.MatchString(t)
		buona := bordo || comando != confLetta || t == "" || reConfUtile.MatchString(t) || reNonCapito.MatchString(t)
		if !buona || reSegreto.MatchString(t) || password != "" && strings.Contains(t, password) {
			righe[i] = nascosta
			if m := reParola.FindStringSubmatch(t); m != nil && (password == "" || !strings.Contains(m[1], password)) {
				righe[i] = m[1] + " " + nascosta
			}
		}
	}
	return strings.Join(righe, "\n")
}

// Rapporto raccoglie le risposte dello switch ai soli comandi di lettura, per capire un modello che l'app non
// conosce. Dà errore solo se non riesce a entrare: ciò che va storto dopo è scritto nel rapporto.
func Rapporto(a Accesso) (string, error) {
	w, err := collega(a)
	if err != nil {
		return "", err
	}
	defer w.Chiudi()
	var b strings.Builder
	scrivi := func(titolo, comando, testo string, err error) {
		if x := strings.SplitN(testo, "\n", 41); len(x) == 41 && strings.Contains(comando, "mac") {
			testo = strings.Join(x[:40], "\n") + "\n(il resto non serve)"
		}
		fmt.Fprintf(&b, "\n===== %s\n%s\n", titolo, nascondi(comando, testo, a.Password))
		if err != nil {
			fmt.Fprintf(&b, "----- %v\n", err)
		}
	}
	mndp := inAscolto()
	r, err := w.apriTerminale()
	scrivi("Appena entrati", "", r, err)
	muti := 0
	w.shell = map[string]string{}
	for _, c := range comandiRapporto {
		r, err := w.comando(c, map[bool]time.Duration{true: 60 * time.Second, false: 10 * time.Second}[c == confLetta])
		scrivi(c, c, r, err)
		if err == nil {
			w.shell[c] = r
			muti = 0
			continue
		}
		muti++
		// Una configurazione interrotta potrebbe finire sotto il comando dopo, dove si nasconde di meno.
		if c == confLetta || muti == 2 || strings.HasSuffix(strings.TrimSpace(r), "assword:") {
			b.WriteString("\nMi sono fermato qui.\n")
			return b.String(), nil
		}
	}
	b.WriteString("\n===== Cosa ha capito l'app\n")
	s, err := w.Leggi()
	if err != nil {
		fmt.Fprintf(&b, "%v\n", err)
		return b.String(), nil
	}
	w.traccia = func(c, r string, err error) {
		if slices.Contains(comandiRapporto, c) {
			return // c'è già sopra
		}
		scrivi(c, c, r, err)
	}
	mk := <-mndp
	w.LeggiVicini(s, mk.v, mk.err)
	b.WriteString("\n===== Riassunto\n")
	fmt.Fprintf(&b, "Tipo: %s\nModello: %s (provato: %t)\nFirmware: %s\nPorte: %d\nGruppi: %d\nMirror: %s ← %s (attivo: %t)\n", s.Dialetto, s.Modello, s.Provato(), s.Firmware,
		len(s.Porte), len(s.Gruppi), s.Sessione.Destinazione, strings.Join(s.Sessione.Sorgenti, ", "), s.Sessione.Attiva)
	for _, f := range s.Fonti {
		fmt.Fprintf(&b, "%s: %d vicini %s\n", f.Nome, f.Trovati, f.Nota)
	}
	for _, v := range s.Vicini {
		fmt.Fprintf(&b, "%s → %s, porta %s, %s, %s, %s (%s)\n", v.Porta, v.Nome, v.SuaPorta, v.Indirizzo, v.MAC, v.Modello, strings.Join(v.Da, ", "))
	}
	return b.String(), nil
}
