# Contribuire

## Un modello non ancora provato

1. Nell'app premi **Rapporto** (o **Salva un rapporto di lettura**, sotto l'errore). Usa solo comandi di lettura.
2. **Prima di pubblicarlo leggilo e sostituisci** nomi, indirizzi IP e MAC, descrizioni delle porte e apparati vicini: password e
   chiavi sono nascoste, questi dati no.
3. Apri una issue con modello, firmware e rapporto ripulito.

I passi per provare anche la scrittura sono in [`docs/modelli.md`](docs/modelli.md).

## Codice

- `go test ./...` deve passare: le prove usano uno switch finto (`internal/finto`), non serve averne uno.
- Nelle prove usa indirizzi `192.0.2.x`, MAC `02:00:00:…` e nomi inventati.
- Un problema di sicurezza non va descritto in una issue pubblica: usa la segnalazione privata di GitHub, scheda **Security**.
