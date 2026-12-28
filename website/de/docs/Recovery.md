---
tags:
  - Fehlersuche
  - Server-Admin
source_hash: 6b26b65d1bc8
---

# Wiederherstellung

Was zu tun ist, wenn du nicht mehr ins Panel kommst.

## Ausgesperrt: Passwort oder zweiter Faktor verloren {#locked-out-lost-password-or-second-factor}

**Für:** Server-Admins (braucht root auf dem Server).
{ .hs-for }

Hast du dein Passwort vergessen oder deine Authenticator-App oder deine Passkeys verloren, kann ein Admin dein Konto im Panel zurücksetzen. Bist **du der letzte Admin**, kann das niemand für dich tun, deshalb hat Hostashi dafür einen Befehl auf dem Server.

1. Melde dich per SSH am Server an und werde root.
2. Führ aus:

   ```sh
   hostashi user recover <username>
   ```

3. Hostashi entfernt das Passwort und jeden zweiten Faktor dieses Kontos, beendet seine Sitzungen, aktiviert es, falls es deaktiviert war, und gibt einen Einladungslink aus:

   ```text
   The account kim (admin) has no password and no second factor now, and its sessions ended.
   Open this link before 2026-11-21 23:40 CET to set a new password:

     https://panel.example.com:8443/#/invite/…
   ```

4. Öffne den Link innerhalb von **24 Stunden**, setz ein neues Passwort und füg wieder einen zweiten Faktor hinzu.

Der Link wird nur im Terminal des Servers ausgegeben. Behandle ihn wie ein Passwort: Wer ihn zuerst öffnet, übernimmt das Konto.

### Der Link enthält `<panel address>` {#the-link-says-panel-address}

Der Befehl liest die Panel-Adresse aus `/etc/hostashi/hostashi.env`. Steht dort keine Adresse, gib sie selbst an:

```sh
hostashi user recover -public-url https://panel.example.com:8443 <username>
```

### Fehlermeldungen {#error-messages}

| Meldung | Bedeutung |
|---------|-----------|
| `must run as root` | Führ den Befehl als root aus, zum Beispiel mit `sudo`. |
| `no account "<name>"` | Es gibt kein Konto mit diesem Namen. Gemeint sind die Login-Namen, nicht die Anzeigenamen. |
| `database /var/lib/hostashi/hostashi.db: …` | Die Panel-Datenbank liegt nicht dort, wo Hostashi sie erwartet. Gib ihren Pfad mit `-db PFAD` an. |
