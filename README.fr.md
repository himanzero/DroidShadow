# DroidShadow

<p align="center">
  <a href="README.md">English</a> ·
  <a href="README.zh-CN.md">简体中文</a> ·
  <a href="README.ja.md">日本語</a> ·
  <strong>Français</strong>
</p>

[![Release](https://img.shields.io/github/v/release/himanzero/DroidShadow)](https://github.com/himanzero/DroidShadow/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/himanzero/DroidShadow/total)](https://github.com/himanzero/DroidShadow/releases)
[![Stars](https://img.shields.io/github/stars/himanzero/DroidShadow?style=flat)](https://github.com/himanzero/DroidShadow/stargazers)
[![Platform](https://img.shields.io/badge/Platform-macOS%20%7C%20Linux%20%7C%20Windows%20%7C%20Android-blue.svg)](#contenu-du-pack-release)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

![DroidShadow Social Preview](docs/assets/social-preview.png)

**DroidShadow** est un outil de sauvegarde chiffrée pour Android, gratuit, open-source et **sans root**. Voyez-le comme une « Time Machine » locale et privée sur votre propre ordinateur (**macOS / Linux / Windows**) ou disque SSD externe :

- **Sans cloud, sans root** : Vos photos, vidéos, fichiers, contacts, SMS, journaux d'appels et agendas restent chiffrés dans un coffre local que seule votre phrase secrète peut déverrouiller.
- **Sauvegardes incrémentales rapides** : Les fichiers en double et les blocs inchangés ne sont stockés qu'une seule fois, ce qui économise de l'espace disque et accélère les sauvegardes suivantes.
- **Interface Web & Mobile intuitive** : Parcourez vos instantanés, prévisualisez photos/vidéos/PDF, exportez vos contacts (`.vcf` / `.csv`) et restaurez vos fichiers depuis le navigateur—ou programmez des sauvegardes sans fil automatiques depuis l'application Android.

---

## Contenu du pack Release

Téléchargez l'archive correspondant à votre ordinateur depuis [**GitHub Releases**](https://github.com/himanzero/DroidShadow/releases/latest). Chaque pack est **prêt à l'emploi** : l'outil officiel `adb` et l'APK compagnon Android sont déjà inclus, vous n'avez donc **pas** besoin d'installer d'outils de développement ni de copier l'APK manuellement.

| Plateforme | Fichier à télécharger | Contenu de l'archive | Ce que vous devez ouvrir |
| :--- | :--- | :--- | :--- |
| **macOS** | `DroidShadow-v*-macos-*.zip` | `DroidShadow.app` (intègre le serveur, l'interface Web, `adb` et l'APK compagnon), `ADB_NOTICE.txt` | **Double-cliquez sur `DroidShadow.app`** (se loge dans la barre de menus en haut et ouvre l'interface dans votre navigateur). |
| **Windows** | `DroidShadow-v*-windows-amd64.zip` | `droidshadow.exe`, `adb.exe`, `AdbWinApi.dll`, `AdbWinUsbApi.dll`, `DroidShadow-*.apk`, `ADB_NOTICE.txt` | **Double-cliquez sur `droidshadow.exe`**. Gardez `adb.exe` et les fichiers `.dll` dans le même dossier. |
| **Linux** | `DroidShadow-v*-linux-amd64.tar.gz` | `droidshadow`, `adb`, `DroidShadow-*.apk`, `ADB_NOTICE.txt` | **Lancez `./droidshadow`**. Gardez `adb` dans le même dossier. |
| **Android (autonome)** | `DroidShadow-v*.apk` | Installeur de l'application compagnon | Utile uniquement si vous souhaitez installer ou mettre à jour l'app sur le téléphone sans passer par le PC. |

> **Astuce** : Inutile de transférer manuellement `DroidShadow-*.apk` sur votre téléphone. Une fois le serveur PC lancé et le téléphone connecté, cliquez simplement sur **Install Phone App** dans l'interface Web pour l'installer automatiquement.

---

## Démarrage rapide (3 étapes)

1. **Lancer DroidShadow sur votre ordinateur**
   - Décompressez l'archive et ouvrez `DroidShadow.app` (macOS), `droidshadow.exe` (Windows) ou `./droidshadow` (Linux).
   - Votre navigateur par défaut s'ouvre automatiquement. (Sur macOS, cliquez à tout moment sur l'icône dans la barre de menus pour ouvrir l'interface, afficher le coffre dans le Finder ou quitter proprement.)
2. **Créer ou déverrouiller votre Coffre (Vault)**
   - Choisissez un dossier de destination (par défaut `~/DroidShadowVault`, ou un SSD externe) et définissez une phrase secrète solide.
   - Votre phrase secrète n'est jamais enregistrée sur disque : vous seul pouvez déchiffrer vos sauvegardes.
3. **Connecter votre téléphone**
   - **Option 1 (Câble USB)** : Activez le *Débogage USB* sur votre téléphone (cliquez sur l'icône Bouclier ou la pastille USB dans l'interface Web pour un guide pas à pas) et branchez le câble.
   - **Option 2 (Wi-Fi ADB)** : Activez le *Débogage sans fil* (Android 11+), cliquez sur **Wi-Fi ADB** dans l'interface Web et jumelez avec le code à 6 chiffres.
   - **Option 3 (100 % sans fil sans USB)** : Installez l'application Android et scannez le code **mTLS QR** dans l'interface Web—aucun câble USB ni Option pour les développeurs requis au quotidien.

---

## Quel mode choisir ? (PC seul vs App mobile)

### 1. Utiliser uniquement le PC (sans installer l'app sur le téléphone)

Vous pouvez utiliser DroidShadow **sans rien installer sur votre téléphone**. Branchez-le en USB ou Wi-Fi ADB et lancez la sauvegarde depuis l'ordinateur :

- **Ce qui est sauvegardé** :
  - **Stockage partagé (`/sdcard`)** : Photos, vidéos, téléchargements, documents, musique et fichiers exportés par vos applications.
  - **Inventaire des applications installées** : Liste consultable de vos applications (nom du paquet, version, source d'installation) sans alourdir la sauvegarde avec les fichiers APK.
  - **Infos matérielles/OS** et, en option, la **disposition de l'écran d'accueil**.
- **Ce que vous pouvez aussi faire sur PC** :
  - Parcourir la chronologie des instantanés, prévisualiser photos/vidéos/audio/PDF/texte dans le navigateur, ou télécharger des fichiers / archives `.zip`.
  - Restaurer vers le téléphone (y compris en mode **Bac à sable sécurisé** dans `/sdcard/DroidShadow_TestRestore/` sans rien écraser).
  - Vérifier l'intégrité du coffre en mémoire sans écrire de fichiers temporaires.
- **Limite du mode PC seul** : Android empêchant `adb` (sans root) de lire les bases privées du système, **le mode PC seul ne peut pas sauvegarder les Contacts, SMS, Journaux d'appels ni l'Agenda**.

### 2. Avec l'application Android : les 3 modes de sauvegarde comparés

Une fois l'application **DroidShadow** installée sur le téléphone, vous débloquez la sauvegarde des données personnelles et l'automatisation sans fil. Voici la différence exacte entre les trois façons de lancer une sauvegarde :

| Critère | Sauvegarde lancée depuis le **PC**<br>*(Bouton sur PC)* | **Sauvegarde sans fil (`mTLS`)** depuis le téléphone<br>*(Bouton dans l'app)* | **Déclenchement ADB PC** depuis le téléphone<br>*(Télécommande)* |
| :--- | :--- | :--- | :--- |
| **Principe** | Le PC transfère en USB (100 % filaire) ou Wi-Fi ADB ; si LAN `mTLS` est appairé, la **synchronisation hybride intelligente** envoie `/sdcard` et les données personnelles via LAN `mTLS` rapide, puis n'utilise le Wi-Fi ADB ciblé que pour `Android/data`, `obb`, apps et écran d'accueil dans un seul instantané atomique. | L'app scanne les fichiers et envoie les blocs chiffrés au PC via Wi-Fi. | Le téléphone sert de télécommande pour ordonner au PC de lancer une sauvegarde ADB complète (ou hybride). |
| **USB / Options développeur requis ?** | Oui (Débogage USB ou Wi-Fi ADB). | **Non** (il suffit de scanner le **mTLS QR** une fois). | Oui (le PC et le téléphone doivent déjà être connectés en USB ou Wi-Fi ADB). |
| **Stockage partagé (`/sdcard`)** | ✅ Oui | ✅ Oui (règles d'exclusion synchronisées) | ✅ Oui |
| **Contacts, SMS, Appels, Agenda** | ⚠️ Synchronisation via l'app mobile ou l'onglet **Personal Data** | ✅ **Oui (inclus automatiquement)** | ⚠️ Synchronisation via l'app mobile ou l'onglet **Personal Data** |
| **`Android/data`, `obb` & Liste d'apps** | ✅ Oui *(selon limites OS)* | ❌ Bloqué par le bac à sable Android<br>*(le serveur conserve la dernière base ADB)* | ✅ Oui *(selon limites OS)* |
| **Disposition écran d'accueil** | ✅ En option | ❌ Non pris en charge | ✅ En option *(case juste sous le bouton)* |
| **Sauvegarde automatique planifiée** | ❌ Manuel (ou cron CLI) | ✅ **Oui** (`6h` / `12h` / `24h`, Wi-Fi + charge en option) | ❌ Déclenchement manuel ponctuel |
| **Idéal pour** | Première sauvegarde complète, gros transferts vidéo en USB, inventaire d'apps. | **Sauvegardes quotidiennes sans effort** (photos + contacts/SMS la nuit en charge sur Wi-Fi). | Lancer une sauvegarde ADB complète depuis le canapé quand le PC est allumé et connecté en Wi-Fi ADB. |

![DroidShadow Android Companion App](docs/assets/android-companion.png)

### 3. Restaurer vos données

- **Fichiers & Dossiers** : Restaurez dans un dossier du PC, téléchargez en `.zip`, ou renvoyez directement vers `/sdcard` (mode Ignorer, Écraser, ou **Bac à sable sécurisé** `/sdcard/DroidShadow_TestRestore/` avec nettoyage en un clic).
- **Contacts, SMS, Appels & Agenda** : Restaurez directement depuis l'onglet **Restore** de l'app Android (ou depuis **Personal Data** sur PC) avec déduplication automatique—ou exportez vos contacts en `.vcf` (vCard 3.0) / `.csv` pour Android ou iPhone.

---

## Aperçu de l'interface Web

8 langues intégrées (`Français`, `English`, `简体中文`, `繁體中文 (香港 / 台灣)`, `日本語`, `한국어`, `Español`) avec **10 palettes artistiques claires et sombres** (**Prism Pearl**, **Bauhaus Gallery**, **Monet Waterlily**, **Kyoto Matcha**, **Terracotta Sun**, **Prism Twilight**, **Nordic Fjord**, **Tokyo Cyber**, **Velvet Rose**, **Espresso Gold**) :

| Prism Twilight (Sombre) | Prism Pearl (Clair) |
| :---: | :---: |
| ![Web UI Prism Twilight](docs/assets/webui-twilight.png) | ![Web UI Prism Pearl](docs/assets/webui-pearl.png) |

---

## Questions fréquentes (FAQ)

- **Puis-je sauvegarder plusieurs téléphones dans le même coffre ?**
  Oui. Chaque instantané est associé à l'identité de l'appareil (et vous pouvez lier un `device_id` matériel vérifié dans les paramètres de l'app) afin que les sauvegardes de différents téléphones—même d'un modèle identique—restent bien séparées.
- **Pourquoi certains messages 5G/RCS ou codes OTP bancaires manquent-ils dans les SMS ?**
  Sans root, les applications tierces n'ont accès qu'à la base standard `content://sms`. Les discussions 5G/RCS opérateur et certains SMS OTP protégés par le constructeur restent isolés par le système.
- **Pourquoi la sauvegarde sans fil `mTLS` ne lit-elle pas `Android/data` ou `Android/obb` ?**
  Android interdit aux applications classiques d'accéder à ces dossiers sans root ni ADB. DroidShadow conserve automatiquement vos dernières entrées `Android/data` et `Android/obb` capturées via ADB dans les instantanés sans fil suivants.
- **Que se passe-t-il si j'oublie ma phrase secrète ?**
  Il n'existe **aucune porte dérobée ni réinitialisation**. Votre phrase secrète dérive la clé uniquement en mémoire et n'est jamais stockée—conservez-la précieusement dans un gestionnaire de mots de passe.

---

## Pour les utilisateurs avancés et développeurs

<details>
<summary><strong>Utilisation en ligne de commande (Démarrer le serveur / CLI / Scripts)</strong></summary>

```bash
# 0. Démarrer le serveur local en CLI (Web UI + API HTTP + /mcp + mTLS LAN :8766)
./droidshadow desktop                                     # Démarrer et ouvrir le navigateur (instance unique)
./droidshadow serve                                       # Démarrer sur 127.0.0.1:8765 (déverrouiller le coffre dans le navigateur)
./droidshadow serve --addr 127.0.0.1:8765 --no-ui         # API + /mcp uniquement (--token <secret> ou --tls-addr off optionnels)

# 1. Inspecter le serveur actif et les appareils en JSON (scripts / agents IA)
./droidshadow status --json
./droidshadow devices --json
./droidshadow snapshots --json                            # Se rattache automatiquement au serveur déverrouillé (sans mot de passe)

# 2. Initialiser un coffre chiffré
export DROIDSHADOW_PASSWORD="your-strong-passphrase"
./droidshadow init --repo ~/Backups/MyPhone.shadowrepo

# 3. Lancer une sauvegarde ADB (complète puis incrémentale)
./droidshadow backup-adb --repo ~/Backups/MyPhone.shadowrepo

# 4. Sauvegarder un dossier local du PC dans le même coffre
./droidshadow backup-dir --repo ~/Backups/MyPhone.shadowrepo --src ~/Documents/Notes

# 5. Lister les instantanés directement depuis un coffre sur disque
./droidshadow snapshots --repo ~/Backups/MyPhone.shadowrepo --json

# 6. Exporter l'inventaire des apps ou infos appareil en JSON
./droidshadow export-structured --repo ~/Backups/MyPhone.shadowrepo --kind installed_apps

# 7. Démarrer le serveur en pré-déverrouillant un coffre précis
./droidshadow serve --repo ~/Backups/MyPhone.shadowrepo --addr 127.0.0.1:8765

# 8. Restaurer le dernier instantané dans un dossier local
./droidshadow restore --repo ~/Backups/MyPhone.shadowrepo --snapshot latest --dest ~/RestoredPhone

# 9. Vérifier l'intégrité en mémoire (sans écriture disque)
./droidshadow verify --repo ~/Backups/MyPhone.shadowrepo
./droidshadow verify --repo ~/Backups/MyPhone.shadowrepo --snapshot latest --json

# 10. Purger les anciens instantanés et compacter les blocs inutilisés
./droidshadow gc --repo ~/Backups/MyPhone.shadowrepo --keep-last 5
```

Sous Windows PowerShell, remplacez `./droidshadow` par `.\droidshadow.exe` et utilisez `$env:DROIDSHADOW_PASSWORD = "your-strong-passphrase"`.

</details>

<details>
<summary><strong>Intégration Agents IA (Serveur MCP HTTP / Stdio intégré & CLI JSON)</strong></summary>

DroidShadow intègre un serveur **Model Context Protocol (MCP)** en pur Go sans dépendance supportant **Streamable HTTP en loopback (`http://127.0.0.1:8765/mcp`, recommandé et indépendant du chemin d'installation)** ainsi que **stdio (`droidshadow mcp`)**, et une CLI JSON attachée au démon local (`droidshadow status --json`, `droidshadow devices --json`, `droidshadow snapshots --json`) pour **Claude Desktop, Claude Code, Cursor, Windsurf, Antigravity et Codex**.

- **Configuration en un clic** : ouvrez **Paramètres → Connecter des agents IA locaux** pour copier la config **MCP HTTP**, **MCP Stdio** ou **CLI Claude Code**. Pour stdio, DroidShadow maintient un lien symbolique privé à l'application (`os.UserConfigDir()/DroidShadow/bin/droidshadow`, sans toucher au `PATH` système) et le supprime automatiquement dès que l'accès IA est désactivé.
- **Garde-fous de confidentialité L0–L3** :
  - **L0 Lecture seule** : état, appareils ADB connectés et mTLS appairés, métadonnées des instantanés, recherche de chemins, vérification sans disque et aperçu GC en lecture seule (zéro donnée personnelle).
  - **L1 Opérations sûres** : sauvegardes ADB incrémentales, synchro Companion, reconnexion ADB Wi-Fi, règles d’exclusion et export local (`skip` uniquement, répertoires système/identifiants bloqués) ou bac à sable sécurisé (`/sdcard/DroidShadow_TestRestore/`).
  - **L2 Données personnelles (désactivé par défaut)** : opt-in explicite par catégorie (`contacts`, `sms`, `call_logs`, `calendar`, 50 entrées max) avec masquage inconditionnel des codes OTP SMS.
  - **L3 Humain uniquement** : déverrouillage du coffre, suppression d’instantanés, GC destructif, écrasement `/sdcard` et révocation d’appareils ne sont jamais exposés aux agents.
- **Skill Agent portable** : voir [integrations/agent-skill/SKILL.md](integrations/agent-skill/SKILL.md).

</details>

<details>
<summary><strong>Compiler depuis les sources (Go, React Web UI, macOS App, Android APK)</strong></summary>

**Prérequis** : Go 1.27+, Node.js 22+ (si modification de `web/`), Android Platform Tools (`adb`), et JDK 17+ / Android SDK Platform 36 (pour `android/`).

- **Interface Web** :
  ```bash
  cd web && npm install && npm run build
  ```
- **Binaire serveur** :
  ```bash
  cd server && go build -o ./bin/droidshadow ./cmd/droidshadow
  ./bin/droidshadow
  ```
- **Application macOS (barre de menus)** *(nécessite Xcode Command Line Tools)* :
  ```bash
  ./scripts/build_macos_app.sh [--adb /path/to/adb]
  open build/DroidShadow.app
  ```
- **APK compagnon Android** :
  ```bash
  ./scripts/build_android_apk.sh --debug             # Compiler l'APK debug
  ./scripts/build_android_apk.sh --debug --install   # Compiler et installer via adb
  ./scripts/build_android_apk.sh --init-keystore     # Générer le keystore de signature
  ./scripts/build_android_apk.sh --release           # Compiler l'APK release signé
  ```

</details>

<details>
<summary><strong>Structure du dépôt et documentation technique</strong></summary>

```text
DroidShadow/
├── android/               # Application compagnon Android (Kotlin + Jetpack Compose)
├── integrations/          # Skill Agent IA portable (SKILL.md)
├── docs/
│   ├── ARCHITECTURE.md         # Carte système et frontières des modules
│   ├── ROADMAP.md              # Priorités actives, jalons et prochaines actions
│   ├── SECURITY_BOUNDARIES.md  # Zones de confiance, chiffrement, privilèges et exercices de restauration
│   ├── PROTOCOL.md             # Spécification du protocole de sync HTTP/mTLS v1
│   └── VERIFICATION.md         # Matrice de tests, parité i18n et exercices
├── key_decisions/              # ADR par module (voir key_decisions/INDEX.md)
├── dev_logs/                   # Journaux chronologiques de développement
├── macos/                      # Hôte barre de menus macOS natif (Swift / AppKit)
├── scripts/                    # Scripts d'empaquetage (macOS .app & Android APK)
├── server/                     # Serveur Go (dépôt FastCDC, transport ADB, API HTTP, Web UI intégrée)
└── web/                        # Interface Web React 19 + TypeScript + Vite
```

- [Carte système et architecture (en anglais)](docs/ARCHITECTURE.md)
- [Feuille de route active (en anglais)](docs/ROADMAP.md)
- [Frontières de sécurité et risques (en anglais)](docs/SECURITY_BOUNDARIES.md)
- [Spécification du protocole HTTP v1 (en anglais)](docs/PROTOCOL.md)
- [Matrice de vérification (en anglais)](docs/VERIFICATION.md)
- [Index des décisions d'architecture ADR (en anglais)](key_decisions/INDEX.md)

</details>

---

## Feuille de route

- Intégration optionnelle de Shizuku (`Android/data`, `Android/obb`) et icônes de barre système natives pour Windows / Linux (voir [docs/ROADMAP.md](docs/ROADMAP.md) pour les critères et prochaines étapes).

## Licence

Ce projet est distribué sous licence [MIT](LICENSE).
