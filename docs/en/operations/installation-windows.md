<!-- translated from docs/operations/installation-windows.md sha256:8c32bba02397cce7f1623666633eca7a4fab44f598b02cd46474a2903d0842f3 -->

# Installing ProtoFlix on Windows

> **In preparation.** No published version of ProtoFlix contains the Windows installer yet. This guide describes what will come with the first one; the installation has been tried on one PC only.

ProtoFlix installs as a service: it starts with Windows, even before anyone signs in, and keeps going when the browser window is closed.

## What you need

- Windows 10 (version 1809 or later) or Windows 11, 64-bit (x86-64). ARM PCs and Windows Server are not supported.
- An administrator account on the PC, for the installation only.
- About 1 GB free on the Windows disk, plus room for posters and conversions.
- To convert with the graphics card: its usual driver, up to date.

There is nothing else to install: ProtoFlix brings its own database and its own FFmpeg.

## Download and check

The file is called `protoflix-<version>-windows-amd64-setup.exe`. It is in `https://updates.protoflix.club/stable/<version>/`, with `SHA256SUMS`, the list of digests.

**Check it before you run it.** The installer is not signed with a certificate Windows recognizes, so this check is what proves the file is the right one. In PowerShell, from the downloads folder, with your version's number:

```powershell
Get-FileHash .\protoflix-<version>-windows-amd64-setup.exe -Algorithm SHA256
```

The digest shown must be the one on the same line in `SHA256SUMS` (upper or lower case does not matter). If it differs, do not open the file, and download it again.

To also check that `SHA256SUMS` really comes from the project, you need `openssl` (Git for Windows brings it): the command is in [Backup, restore and upgrades](backup-restore-upgrade.md), "Provenance of binaries".

## Windows' warnings

- **"Windows protected your PC"** (SmartScreen): Windows does not know the publisher. If the digest is right, click **More info**, then **Run anyway**.
- **"Unknown publisher"**: the permission request that follows says so too. Answer **Yes**.
- **Smart App Control**: when it is on, it **blocks** the installer, and no button lets you past it. It is found on some fresh installations of Windows 11, in **Windows Security**, **App & browser control**. We do not advise turning it off for ProtoFlix: it protects the whole PC, and depending on the version of Windows it cannot be turned back on without reinstalling. Install ProtoFlix on another machine instead, or with Docker.

## Install

1. Run the file and accept the permission request. ProtoFlix's window opens; click **Install**.
2. The installer puts the files in place, creates the service, opens the firewall for the private network, then waits for the server to respond. The window shows where it is.
3. At the end, it shows the **setup code**. **Open ProtoFlix** opens the page where you create the first account, with the code already copied, ready to paste: see [first steps](../guide/first-steps.md). It also warns you if your network is classed as "public".
4. **Choose my folders** shows ProtoFlix where your films are, on this PC or on a NAS. You can do it later.

ProtoFlix is then on the desktop, in the Start menu, next to the clock, or at `http://localhost:8097` on this PC.

## The icon next to the clock

The red triangle next to the clock says that the server is running; it turns grey when the server is stopped. A click opens ProtoFlix. A right click offers to open your folders and your NAS, and to restart or stop the server. Whoever installed ProtoFlix does so without another question; for another account of the PC, Windows asks for an administrator. Opening a folder or a NAS always asks for one.

**You cannot see it?** Windows 11 puts new icons behind the small arrow, to the left of the clock. Drag it to the taskbar to keep it there.

**Quit ProtoFlix** stops the server, then removes the icon: nothing runs any more, and the TV and the phone no longer find your films. The **ProtoFlix** shortcut, on the desktop and in the Start menu, starts the server again and opens the page. The server also starts again with Windows.

**Hide the icon** leaves the server running. It comes back the next time you sign in. To be rid of it: **Settings**, **Apps**, **Startup**, then turn **ProtoFlix** off.

The code changes each time the server starts, and only the PC's administrators can read it. To read it again, in PowerShell **opened as administrator** (right-click the Start menu, **Terminal (Admin)**):

```powershell
Get-Content "$env:ProgramData\ProtoFlix\data\setup-code"
```

To install with no window and no question, from an administrator's PowerShell:

```powershell
Start-Process .\protoflix-<version>-windows-amd64-setup.exe /quiet -Wait
```

## Reaching the server from the TV and the phone

The installer opens the firewall **on private networks only**. Windows often files a new network among the public ones: the TV and the phone then cannot find the server.

To change it: **Settings**, **Network & internet**, then your connection (**Ethernet**, or **Wi-Fi** and the network's properties), and **Private network**. Do it only for your home network, never for a hotel's or a café's.

Another firewall, brought by an antivirus, has its own rules: allow TCP port 8097 there.

Port 8097 must not be opened to the internet as it is: see "Remote exposure" in [Deployment](deployment.md).

## Giving access to your folders

The service has its own account, `NT SERVICE\ProtoFlix`, which has no password. It can usually read folders on data disks, but not those in your profile (**Videos**, **Desktop**, **Downloads**), nor those you have closed.

To open a folder to it, start **ProtoFlix - Folders and NAS** from the Start menu, then choose **A folder of this PC**:

- **Read only** is enough to watch everything;
- **Read and put away** also lets it put downloads there, and delete a film when you ask for it.

These folders come first when you make a library. **Remove** closes the access again; your files do not move. The window refuses folders that are too wide, such as Windows or your whole profile. The same page stops and starts the server.

From the command line, in an administrator terminal (`RX` to read, `M` to put away as well):

```powershell
icacls "D:\Films" /grant "NT SERVICE\ProtoFlix:(OI)(CI)RX"
```

The command adds this right and leaves the others alone. To remove it: `icacls "D:\Films" /remove "NT SERVICE\ProtoFlix"`. A folder opened this way is not listed in the window.

**A USB disk.** ProtoFlix watches its libraries' folders, so Windows may say the disk is in use when you want to eject it. Stop the service first (`Stop-Service ProtoFlix`), eject the disk, then start it again (`Start-Service ProtoFlix`).

## Films on a NAS

**A letter such as `Z:` does not work**: it belongs to your session, and the service does not see it. Give the share by its name instead: **ProtoFlix - Folders and NAS** in the Start menu, then **A NAS**. The window asks for the address (`\\nas\films`), the name and password of an account **on the NAS**, and tries them.

The server opens the share within a minute, without restarting, then by itself at each start-up and after a cut. Then add the library under the same name, `\\nas\films`.

From the command line, in an administrator terminal:

```powershell
& "$env:ProgramFiles\ProtoFlix\protoflix.cmd" share add \\nas\films
```

- See the shares: `& "$env:ProgramFiles\ProtoFlix\protoflix.cmd" share list`
- Remove one: `& "$env:ProgramFiles\ProtoFlix\protoflix.cmd" share remove \\nas\films`

**The NAS password is not in ProtoFlix's backups.** Windows encrypts it for this PC only, in `C:\ProgramData\ProtoFlix\shares.json`. After a restore, or on another PC, add the share again.

It is best to create an account on the NAS for ProtoFlix alone, with the right to read only. A share is not watched: new files come in at the daily pass, or when you start a scan.

## Where things are

| Location | Contents |
|---|---|
| `C:\Program Files\ProtoFlix` | The program, one folder per version |
| `C:\ProgramData\ProtoFlix\protoflix.env` | Your settings, kept across updates |
| `C:\ProgramData\ProtoFlix\shares.json` | The NAS shares and their passwords, encrypted for this PC |
| `C:\ProgramData\ProtoFlix\folders.json` | The list of folders opened to ProtoFlix |
| `C:\ProgramData\ProtoFlix\data` | The database, the keys, the posters and the logs |

The folder `C:\ProgramData\ProtoFlix` is closed to the PC's other accounts: you need a terminal or an editor opened as administrator. Do not give anyone the right to read it: it holds the server's keys.

**Changing a setting.** Open the file, write a `NAME=value` line ([list of settings](deployment.md#2-configuration)), then restart the service:

```powershell
notepad "$env:ProgramData\ProtoFlix\protoflix.env"
```

```powershell
Restart-Service ProtoFlix
```

If you change the port, the firewall rule has to change too.

## When something is wrong

- **Is the service running?** `Get-Service ProtoFlix`. After a failure, Windows starts it again by itself.
- **The server's log** is in `C:\ProgramData\ProtoFlix\data\logs`.
- **If it does not start**, the reason is in Windows' **Event Viewer**: **Windows Logs**, **Application**, source **ProtoFlix**. Or, in PowerShell:

```powershell
Get-WinEvent -FilterHashtable @{ LogName = 'Application'; ProviderName = 'ProtoFlix' } -MaxEvents 20 | Format-List TimeCreated, Message
```

**A sleeping PC serves nothing.** A PC that goes to sleep cuts playback and disappears from the TV. In **Settings**, **System**, **Power**, set sleep to **Never** when plugged in; the screen itself may turn off. On a laptop, also choose what closing the lid does.

## Updating

As on Linux: in one click in **Server management**, or on its own at night if you chose so. The server checks the new version's signature, waits for playback to end, then switches. If the new version does not respond, the old one comes back, with the database from before. Windows asks no question.

You can also run the new version's installer over the old one: your data and settings stay, and it rolls back the same way. Run with the version already in place, it repairs it. It refuses to install an older version.

## Uninstalling

In **Settings**, **Apps**, **Installed apps**, choose **ProtoFlix**, then **Uninstall**. The window asks what to do with your accounts and settings: keep them (the choice it offers) or erase everything. The program, the services and the firewall rules go; the uninstaller's own file goes the next time Windows restarts. If you keep it, your data stays in `C:\ProgramData\ProtoFlix`, and a new installation finds it again.

In an administrator terminal, without a window:

```powershell
Start-Process "$env:ProgramFiles\ProtoFlix\uninstall.exe" "uninstall /quiet" -Wait
```

With `/purge`, the data is erased too, **with no way back**:

```powershell
Start-Process "$env:ProgramFiles\ProtoFlix\uninstall.exe" "uninstall /quiet /purge" -Wait
```

Your films are never touched. Access given to your folders closes if you erase everything; access given with `icacls` stays.

## Coming from a server started by hand

If you already ran `protoflix` yourself on Windows, your accounts and what you watched come over by copying its data folder, the one `PROTOFLIX_DATA_DIR` named:

1. Stop the old server, and keep its folder: it remains your backup.
2. Install ProtoFlix, **without creating an account**.
3. In an administrator terminal, stop the service, empty the new folder and copy the old one in its place. Replace `D:\old` with yours:

```powershell
Stop-Service ProtoFlix
```

```powershell
robocopy "D:\old" "$env:ProgramData\ProtoFlix\data" /MIR
```

```powershell
Start-Service ProtoFlix
```

`/MIR` erases from the new folder whatever is not in the old one: check the order of the two paths before you confirm. Copy the **whole** folder: without the `protoflix.key` key, the passwords and keys kept in the database are lost. Then carry your settings over to `protoflix.env`. A library named by a network letter (`Z:\Films`) has to be given again under its name `\\nas\films`.

## What differs from Linux

- **External modules** are closed for now when there is no signed Windows version. They also stay closed if the PC cannot isolate them; the server then says why. Features that come with ProtoFlix are not affected.
- **Conversion** runs in an isolated space, with no network and no access to your folders, as on Linux.
- **Watching** only holds each library's own folder: you can rename and move anything inside it. To rename a folder above it, stop the service first.
