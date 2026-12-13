<!-- translated from docs/guide/modules.md sha256:d9e33269e80daba6f7ecb2b6ca017e97f1245c68220176f9a7875ec4ebbf7bcd -->

# Installing and managing modules

A module adds a feature to ProtoFlix: downloads, TV channels, film details, a row on the home page. Some are built into ProtoFlix, others are installed from a repository or a file. When off, a module calls nothing and opens no port. This guide says how to choose them, install them, set them up and remove them. To write a module, see the [module protocol](../api/module-protocol.md).

## Where to find them

Account menu, **Server admin**, then **Modules**. The page has three tabs:

- **Installed**: what this server has, grouped by use (**Getting files**, **Live TV**, **Metadata**, **Music**, **System**). The **All**, **On**, **Needs attention** and **Off** filters help when the list is long, and the `/` key puts the cursor in the search.
- **Catalogue**: what your repositories offer. The number next to the tab counts the updates available.
- **Repositories**: where modules come from.

The **Make a module** button opens the editor, to make a module without writing code.

![The Modules page, Installed tab, with a module's page open](../../captures/modules-installes.webp "The list of modules and the chosen module's page")

## Official, third party and files

A module comes from one of these three places:

- **ProtoFlix's official repository.** Its modules carry the **Official** badge. The server checks the project's signature before installing anything.
- **A third-party repository**, which you add in **Repositories**, **Add a repository** (name, address, public key). ProtoFlix recommends none: a third-party repository proves a module comes from it, not that it is safe. Its modules carry the **Unofficial** badge.
- **A file**, with **From a file** in the catalogue. A file signed by a key the server does not know is refused. A file with no signature is accepted, but it is presented as a development module, neither signed nor reviewed.

A module that does not come from the official repository always asks you to tick **I understand, and I take responsibility for it.** before installing it. Its identifier starts with `x.`: it can never take the place, the settings or the data of an official module.

The catalogue is only read when you ask (**Check the repositories**, then **Check again**), or once a day when the server's updates are on. The repositories see this server's IP address, and nothing else.

## Reading what a module asks for

Before installing, the module's page in the catalogue shows its version, size, category and origin, and above all **What this module will be able to do**:

- **Contacts** a precise address, with the reason given. If the module does not come from the official repository, the reason is quoted as its author's words ("According to its author: …").
- **Sends there**: what goes to that address, for example what each person watches, or one of your secret settings.
- **Direct network access, unchecked, local network and this server included**: the widest of the accesses. Only accept it for a module you trust.
- A role with the server, for example **Add a search to the downloads page**.
- The places where it will show, and to whom (**A row of the home**, **For: everyone**).
- **Keep data, for each person or for itself**, and **Run by itself** at a given pace.

When nothing leaves the server, the page says **It calls nothing outside.** The threat model explains what these accesses allow and what limits them: see the [threat model](../security/threat-model.md).

![A module's page in the catalogue, with the list "What this module will be able to do"](../../captures/modules-fiche-catalogue.webp "What the module will be able to do, before installing it")

## Installing a module

1. **Catalogue** tab: **Check the repositories** (or **Check again**).
2. Choose a module under **To install**, and read **What this module will be able to do**.
3. If it is not official, tick the responsibility box.
4. **Install**.

The installed module arrives **off**: nothing runs until you turn it on. The confirmation message offers **Open**, which leads to its page under **Installed**.

## Turning on and setting up

1. Under **Installed**, turn the module on with its switch.
2. ProtoFlix guides you: what the module will do, then what it needs. If the module needs another module, that one is turned on too. Some have their own screen: linking a Mega-Debrid account, pairing a Freebox, adding an IPTV playlist.
3. The suggested values suit most servers. You can also choose **Later**.

A module that lacks a setting (an API key, for example) shows **Needs setup** and offers **Finish setting up** on its page. Its settings then stay in the **Settings** section of its page. A module in **Error** says why in the same place, and the admin **Overview** flags it too.

## Where a module shows

A module can show itself in the apps: a page of the menu (its address is `/m/<module>/<page>`), a row of the home page, a section or a button on a title's page, a line in the player, or a setting on its own page in the admin.

The **In the apps** section of its page lists these places for the **Site**, the **TV** and **Phones**. For each, you can hide it, or choose its audience: **Everyone**, **Administrators**, **Accounts that download**, **Accounts that watch TV**. **Back to its proposal** cancels your choices. On phones, until you choose, the module follows the site. When off, a module shows nowhere.

![The "In the apps" section of a module, with its places per app](../../captures/modules-dans-les-applications.webp "Choosing where a module shows, and to whom")

## Updating

Updates show in the **Catalogue**, **Updates** group. Open the module, read what changes, then **Update**.

- If the new version asks for more than the previous one, the page says so ("This version asks for more than the previous one: …") and waits for you to tick **I accept these new accesses.**, even for an official module.
- **Update all** applies at once the official updates that ask for nothing new.
- When the server's updates are set to automatic (see [Setting up the server](server-settings.md)), those same updates install on their own, during the installation hours. The others wait for your consent.
- From the server's terminal, on Linux: `sudo protoflix module update` installs these same updates while the server runs. With Docker, this command does not work: use the administration.

## When an update fails

Before an update, the server keeps the module's data. If the new version does not pass its check, the old version comes back on its own, with its data. An automatic update that failed does not install itself again.

You can also go back yourself: the module's page offers **Go back to version …**, which also takes back the data of that version.

A module's files are checked before each start. If they changed since installation, or if the key that signed it was revoked, the module does not start and its page says why.

## Turning off, uninstalling

- **Turn off**: the switch. If other modules depend on it, ProtoFlix names them and turns them off too. Settings, accounts and data are kept: turning it back on puts everything back.
- **Uninstall** (installed modules): turn the module off first, then **Uninstall…** at the bottom of its page. The program, its settings, its tokens and its data go. Films, series and files already imported stay.
- **Erase data…** (built-in modules, which cannot be uninstalled): erases their own settings, tokens and data.

These two actions cannot be undone: they ask you to tick **I understand: this can’t be undone.**

![The bottom of a turned-off module's page, with uninstalling](../../captures/modules-desinstaller.webp "Uninstalling a turned-off module")

## Confinement

Installed modules need a Linux server, on an amd64 or arm64 processor. Each one runs apart there, confined by the kernel (Landlock and a system call filter): it only sees its own folders. If the machine's kernel does not allow this confinement, the catalogue shows **Modules are not confined on this server**: a module could then read the database, the secrets and the account's files. In that case, only install modules you trust.

## Going further

- [Module protocol](../api/module-protocol.md): writing a module.
- [Threat model](../security/threat-model.md): what modules are protected from, and what they are not.
- [Setting up the server](server-settings.md): automatic updates.
