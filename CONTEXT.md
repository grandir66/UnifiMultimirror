# CONTEXT.md — UnifiMultimirror

> Riscritto il 27/12/2026, col passaggio del progetto da Python a Go.

## 1. Cos'è e perché esiste

Imposta il **port mirroring di più porte sorgente** sugli switch UniFi/EdgeSwitch via
SSH: il controller UniFi ne prevede una sola. Stato: **manutenzione**.
I modelli provati sono in `docs/modelli.md`.

## 2. Come è fatto

App in Go dal 27/12/2026, prima era un programma in Python.

- `motore/`: SSH, i tre dialetti (EdgeSwitch: porte `0/x`, gruppi `3/x`; Enterprise: tipo Cisco, porte `tw`/`te`, sessione
  letta da `show monitor session 1`, destinazione `network`; Pro Max: vedi Trappole), scrittura con rilettura, elenco, controllo automatico.
- `app/`: server locale con la pagina e il comando `mantieni`. `mac/`: la finestra. `internal/finto`: lo switch di prova.
- Si costruisce con `scripts/costruisci.sh` (esce in `dist/`, fuori da git), si prova con `go test ./...`.
- Sul Mac: dati in `~/Library/Application Support/UnifiMultimirror/`, password nel Portachiavi (servizio `UnifiMultimirror`),
  programmazione in `~/Library/LaunchAgents/io.github.grandir66.unifimultimirror.*`.

## 3. Trappole

- **Il sensore può non avere una riga di comando**: per sapere se riceve la copia si guardano i suoi avvisi. Traffico fra altri
  apparati, comparso subito dopo «Applica», è la prova.
- **Modelli provati**: l'elenco è `provati` in `motore/rapporto.go`; ci va solo un modello su cui «Applica» è riuscito e il
  traffico è arrivato. Sugli Enterprise il modello viene da `info`, da vedere sullo switch vero.
- **Vicini** (`motore/vicini.go`): LLDP visto giusto sul 48 PoE vero (28/12). Il CDP lì non esiste («non previsto»). CDP,
  tabella MAC ed Enterprise vengono dai manuali: da confrontare con un rapporto vero. MNDP: i MikroTik rispondono, ma
  l'abbinamento alla porta non si è ancora visto; si sentono solo quelli nella rete del computer, e l'annuncio attraversa gli switch.
- **Pro Max: terzo dialetto** (`motore/promax.go`, 0.4.0), scritto sul rapporto vero del 28/12. Le porte accese si leggono solo
  dalla shell (`swctrl port show`), prima di `cli`, e si abbinano per ordine: 33 è `tw1`, 49 è `te1`. Il mirror si fa porta per
  porta, senza gruppi. **Scrittura mai provata**: `mirror session 1 …` viene dai manuali di Cisco Business 220 (stessa risposta a
  `show mirror`) e Grandstream GWN78xx. La destinazione non lascia passare il traffico normale (manca `allow-ingress`).
- **Schema dello switch** (`schema()` in `app/web/index.html`): lo switch non dice com'è fatto il frontale. Dispari sopra e pari sotto da
  16 porte in su; quante stanno a sinistra lo dice la tabella `RAME`, dal numero totale di porte. Un modello nuovo può volere una riga lì. Confermata su un
  USW-Pro-Aggregation vero.
- **Rapporto di lettura**: nomi e indirizzi restano in chiaro, quindi non va messo in questo repo.
- **Il controller UniFi sovrascrive** la configurazione CLI al provisioning o al riavvio: serve «Mantieni in automatico».
- **Controllo automatico**: rimette l'**ultimo mirror applicato dalla finestra**. Chi cambia il mirror a mano sullo switch se lo
  vede tornare indietro. La riga di cron per Linux ha invece le porte scritte dentro: se cambia il mirror va rifatta.
- L'app va in Applicazioni **prima** di accendere l'automatico: la programmazione punta al percorso dell'app.
- Chiave SSH dello switch ricordata al primo collegamento: se cambia, l'app si ferma e lo chiede.
- Enterprise: `comando ?` + Invio **esegue** il comando se completo (20/11): il motore non usa mai `?`.
- Repo **pubblico**: niente IP, nomi di clienti o configurazioni nei commit (`dist/`, `TASKS.md` e i rapporti sono ignorati).
- Credenziali degli switch di un sito: Devices → «Device Updates & Settings» → «Device SSH Settings» (non la
  pagina Gestione, che è la console).
