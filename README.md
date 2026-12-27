# UnifiMultimirror

Tool per la gestione del **port mirroring multi-porta** su switch Ubiquiti UniFi/EdgeSwitch.

Il controller UniFi supporta nativamente solo una singola porta in mirroring. Questo tool permette di configurare **multiple porte source** via CLI SSH, superando questa limitazione.

## L'app (dal 27/12/2026)

App con finestra per Mac, e un file solo per Linux (la pagina si apre nel browser). Non si installa niente.
`bash scripts/costruisci.sh` prepara in `dist/` lo zip per Mac e i due file per Linux.

- **Elenco degli switch**, con lo stato del mirror; password nel Portachiavi del Mac, su Linux si scrive ogni volta.
- **Tabella delle porte**: spunti quelle da copiare, scegli quella che riceve, vedi i comandi prima di mandarli.
- **Applica** scrive, rilegge lo switch e dice «Mirror attivo» solo se combacia.
- **Configurazioni salvate** con un nome, per ogni switch; elenco intero esportabile e importabile (senza password).
- **Mantieni in automatico**: a intervalli rilegge lo switch e rimette l'ultimo mirror applicato, solo se manca o è
  diverso. Sul Mac si accende dalla finestra (launchd); per una macchina Linux la finestra prepara la riga di cron.

```bash
unifimultimirror mantieni --switch <nome o indirizzo>      # con l'elenco di questo computer
unifimultimirror mantieni --indirizzo <ip> --utente admin --impronta SHA256:… \
  --destinazione 0/3 --sorgenti 0/4,0/8 --password-file /etc/unifimultimirror/<ip>.password
```

Esce con 0 se il mirror è a posto o è stato rimesso, con 1 se qualcosa non va, con 2 se il comando è scritto male.

Provata su un USW-Pro-Aggregation vero il 27/12/2026; sugli Enterprise solo con uno switch finto. Il programma in Python
descritto sotto resta finché non si toglie.

## Programma in Python: caratteristiche

- **Interfaccia TUI** (Text User Interface) con navigazione da tastiera
- **Visualizzazione porte** con stato link, VLAN (PVID e Tagged), ruolo mirroring
- **Configurazione interattiva** con selezione checkbox delle porte source
- **Generazione script** riutilizzabili (Bash, Python, comandi puri)
- **Applicazione diretta** della configurazione via SSH
- Supporto per **porte fisiche** e **LAG** (Link Aggregation Groups)

## Screenshot

```
┌──────────────────────────────────────────────────────────────────────────────┐
│     │ Porta │ Descrizione              │ Stato │ PVID │ Tagged        │ Ruolo│
├─────┼───────┼──────────────────────────┼───────┼──────┼───────────────┼──────┤
│ ◀◀  │ 0/3   │ SFP_ 3 - MONITORING PORT │ UP    │ 1    │ 2,4-7,10-12.. │ DEST │
│ [X] │ 0/4   │ SFP_ 4 - SW PROVA A      │ UP    │ 1    │ 2,4-7,10-12.. │ SRC  │
│ [ ] │ 0/5   │ SFP_ 5 - SW 239 CLIENT   │ UP    │ 1    │ 2,4-7,10-12.. │ -    │
│ [X] │ 0/8   │ SFP_ 8 - SW PROVA B AP   │ UP    │ 1    │ 2,4-7,10-12.. │ SRC  │
└─────┴───────┴──────────────────────────┴───────┴──────┴───────────────┴──────┘
```

## Requisiti

- Python 3.8+
- Switch Ubiquiti UniFi o EdgeSwitch con accesso SSH abilitato
- Credenziali admin

## Installazione

```bash
# Clona il repository
git clone https://github.com/tuousername/UnifiMultimirror.git
cd UnifiMultimirror

# Ambiente e dipendenze
python3 -m venv .venv
.venv/bin/pip install -r requirements.txt
.venv/bin/python tui_app.py
```

Dopo **Applica**, il tool rilegge la configurazione dello switch e conferma solo se
destinazione, sorgenti e sessione attiva corrispondono; altrimenti mostra cosa non torna.

### Dipendenze

- `paramiko` - Connessione SSH
- `cryptography` - Crittografia password
- `rich` - Formattazione output CLI
- `textual` - Interfaccia TUI

## Utilizzo

### Interfaccia TUI (consigliata)

```bash
python tui_app.py
```

**Navigazione:**
- `↑/↓` - Muovi cursore
- `Spazio/Enter` - Seleziona/deseleziona porta source
- `D` - Imposta porta come destination
- `A` - Seleziona tutte le porte
- `N` - Deseleziona tutte
- `F10` - Conferma configurazione
- `ESC` - Annulla

**Schermata principale:**
- `R` - Ricarica configurazione dal device
- `C` - Configura mirroring
- `G` - Genera script
- `F5` - Applica configurazione
- `Q` - Esci

### Interfaccia CLI classica

```bash
python main.py
```

Menu testuale con opzioni numerate.

## Script Generati

Quando selezioni "Genera Script", vengono creati 3 file nella cartella `generated/`:

| File | Descrizione |
|------|-------------|
| `mirror_config_*.sh` | Script Bash (richiede `sshpass`) |
| `mirror_config_*.py` | Script Python standalone |
| `mirror_commands_*.txt` | Comandi puri per uso manuale |

### Esempio script Bash

```bash
./generated/mirror_config_20260205_143000.sh
# oppure con password come argomento
./generated/mirror_config_20260205_143000.sh "mypassword"
```

## Switch supportati

- **EdgeSwitch** (es. USW-Pro-Aggregation): porte `0/x`, comandi sotto.
- **USW Enterprise** (es. Enterprise 8 PoE, firmware 7.6): porte `tw1-8`/`te1-2`, riconosciuto da solo; la
  destinazione si imposta in modalità `network` (la porta continua a passare il traffico normale) e la sessione
  si verifica con `show monitor session 1`. Solo dalla TUI.

## Comandi CLI EdgeSwitch

Il tool genera automaticamente i seguenti comandi:

```
cli
enable
configure
no monitor session 1                              # Rimuove sessione esistente
monitor session 1 destination interface 0/3      # Porta monitor
monitor session 1 source interface 0/4           # Porta da monitorare
monitor session 1 source interface 0/8           # Altra porta source
...
monitor session 1 mode                            # Attiva sessione
exit
```

## Note Importanti

- Le modifiche via CLI sono **temporanee** e potrebbero essere sovrascritte dal controller UniFi al prossimo provisioning
- Usa gli script generati per **riapplicare** la configurazione dopo un reboot o provisioning
- L'utente SSH deve essere `admin`

## Struttura Progetto

```
UnifiMultimirror/
├── tui_app.py          # Interfaccia TUI (Textual)
├── main.py             # Interfaccia CLI classica
├── ssh_manager.py      # Gestione connessione SSH
├── config_parser.py    # Parser configurazione switch
├── ui.py               # UI per CLI classica (Rich)
├── script_generator.py # Generatore script
├── requirements.txt    # Dipendenze Python
├── generated/          # Script generati
│   └── .gitkeep
└── README.md
```

## Compatibilità

Testato su:
- USW-Pro-Aggregation (firmware 7.1.26)
- Altri switch UniFi/EdgeSwitch con CLI simile

## Licenza

MIT License

## Autore

Progetto sviluppato per semplificare la gestione del port mirroring multi-porta su reti Ubiquiti.
