<!-- translated from docs/guide/screens.md sha256:ff4308704f281f1769117ea7243973bf6fc2251e8f6931707522a798878239c3 -->

# Watching on the TV, the phone and the browser

ProtoFlix plays in a browser, on an Android TV and on an Android phone. All three talk to your server, and to nothing else. This guide says where to get each app, how to sign in a TV or a phone without typing a password on it, how to control the TV from the phone, and how to keep a film on the phone to watch it offline.

## The three screens

| Screen | What you need | Specifics |
|---|---|---|
| Browser | Nothing to install: your server's address | The full server administration is there. |
| Android TV | The ProtoFlix app for TV | Sign-in by code, screensaver, control from the phone. |
| Android phone | The ProtoFlix app for phones | Offline copies, sending to the TV, **Server** tab for the administrator. |

On an iPhone, an iPad or a TV without Android, open ProtoFlix in the browser.

## Getting the apps

The Android apps are signed by the project. You install them by hand, once:

- **From the website**: the [Download](https://protoflix.club/telecharger/) page has both files, with their fingerprints and the installation steps.
- **From your server**: if the administrator has turned on the **Welcoming friends and family** module, the **Welcome** page offers **Download the TV app** and **Download the app**. The server only hands these files to a signed-in account.

The first time, Android asks you to allow installing an app that comes from somewhere other than the Play Store. Accept, then install.

After that, each app asks your server whether it carries a newer version. If so, it shows "ProtoFlix … is available": tap **Update**, then confirm on Android's screen. An update that is not signed like the installed app is refused.

## Signing in a TV

1. Open ProtoFlix on the TV. It looks for your server on the network and lists it under **Servers found on this network**. If it is not there, type its **Server address**, the one you use in the browser.
2. The TV shows **Connect this TV**, a QR code, the address to open and an 8-character code (for example `ABCD-2345`).
3. Either:
   - Scan the QR code with the phone's camera, no app needed. Sign in if the page asks: it then comes back to **Connect the TV?** with the code already filled in. Tap **Connect the TV**.
   - Without the QR code, open the address the TV shows (for example `192.168.1.20:8096/appareil`) in the browser of a phone or a computer, enter the code (any case, with or without the dash), then **Connect**. Once signed in to the site, the account menu also leads to **Connect a TV**.
   - In the phone app: **My account**, **Sign in a TV**, enter the code, then **Sign in**.
4. The page shows "… is connected" and the TV opens on your account.

The home address only answers on the home Wi-Fi: the TV says so. If the administrator gave a **Public address of the server** (the **Welcoming friends and family** module), the TV shows that one, which also works away from the Wi-Fi. The code changes every 10 minutes: if the page answers **Unknown or expired code**, use the one the TV shows now. Without a phone, the TV offers **Sign in with email and password**, typed with the remote.

![The Connect a device page, in the browser](../../captures/ecrans-connecter-appareil.webp "Signing in a TV or a phone")

![The TV screen with its code and QR code](../../captures/ecrans-tv-code.webp "The code shown by the TV")

## Signing in a phone

The simplest way goes through a browser that is already signed in:

1. In the browser: account menu, **My account**, section **Connect a phone**, **Show the QR code**.
2. In the phone app, choose your server (**Your server**), then tap **Scan a QR code** and point it at the code.
3. The phone asks **Sign in to this server?**: tap **Sign in**.

Under the QR code, the page says how long it is still valid; it is then replaced. If it is no longer renewed, tap **Show a new code**. If the browser reaches the server as `localhost`, the phone cannot reach it: open the page at the server's address on the network (for example `http://192.168.1.20:8096`).

Other ways:

- **Sign in with a code**: the phone shows a code, to enter on the `/appareil` page of a device that is already signed in.
- Email and password, as in the browser.

![The phone sign-in QR code, in My account](../../captures/ecrans-telephone-qr.webp "Signing in a phone without a password")

## Signed-in devices

In **My account**, the **Signed-in devices** list shows every browser, TV and phone signed in to your account. **Sign out** removes one; **Sign out the other devices** removes all of them except this one. Changing your password also signs out the other devices.

## Controlling the TV from the phone

The phone can start a title on the TV, then act as its remote. Everything goes through your server: no Google Cast.

1. On the TV, in the ProtoFlix settings, **Remote from the phone**: check that **Control from the phone** is on.
2. On the phone, open a film or an episode and tap **Play on TV**. The button only appears when a TV can be reached.
3. Choose the TV. It starts playing, and the phone shows the **Remote**: play and pause, **Back 10 s**, **Forward 30 s**, **Next**, **Previous**, **Stop**, audio and subtitles, volume, and arrows to navigate the TV.

The account signed in on the TV controls it without asking. Another account must be accepted on the TV the first time: it shows "… wants to control this TV", with **Accept** and **Refuse**. Accepted accounts are removed in its settings, under **Other accounts allowed on this TV**.

If the phone says "ProtoFlix is not open on this TV", open it on the TV first. For the TV to open it by itself, turn on **Open ProtoFlix on demand** in its settings: Android then asks for the "Display over other apps" permission.

![The remote on the phone, while the TV plays](../../captures/ecrans-telephone-telecommande.webp "The phone controls the TV")

## Keeping a film on the phone

The phone app can keep a copy of a film or an episode to watch it without a network.

1. On the title's page, tap **Download**.
2. Choose the **Copy quality**: **Original quality** (the file as it is if this device plays it, otherwise converted to 1080p), **High · 1080p**, **Medium · 720p** or **Low · 480p**. Each choice gives the approximate size.
3. The server prepares the copy (**Being prepared on the server**), then the phone downloads it. A large file waits for Wi-Fi rather than using mobile data.

Copies appear on the home screen, in the **On this device** row. Without a network, the home screen shows only them. What you watch offline reaches the server once the network is back. **Remove from device** deletes the file from the phone; it can be downloaded again.

What can get in the way:

- "This account can't keep titles on the device": ask the administrator for the right.
- "Too many copies": remove a few first.
- A title received from a linked server can only be kept if copying it is allowed, and it is kept as it is (see [Linking two servers](../operations/federation.md)).

In the browser, the **Downloads** page is something else: a module that brings files onto the server. The browser does not keep offline copies.

![Choosing the copy quality on the phone](../../captures/ecrans-telephone-copie.webp "Keeping a film on the phone")

## Going further

- [During playback](watching.md): tracks, quality, resuming, My list and history.
- [The playback decision](../media/playback-decision.md): how the server chooses what it sends to each device.
