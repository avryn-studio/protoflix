<!-- translated from docs/guide/first-steps.md sha256:571575c071a21974b73503b66b248d05995efa342ecb507bb1b66dd6d2fb6d9f -->

# First steps

This guide goes from a freshly installed server to the first film watched: creating the administrator account, following the first steps list, adding a library, starting playback, inviting someone in the household and connecting a TV. Installation itself is in the [installation guide](../operations/deployment.md).

## Before you start

- ProtoFlix is installed and running on the machine that will be the server.
- You are **on the home network**: the first account can only be created from there.
- You can reach the server's machine (a terminal), to read the setup code.

Open the server's address in a browser, for example `http://192.168.1.20:8097` (the package and the Docker image listen on port 8097).

## Creating the administrator account

On first start, ProtoFlix has no account. It shows **Welcome to ProtoFlix** and asks you to create the **First account**. This account manages the server, and it is also your account for watching.

![First start screen: server language, setup code, server name and account fields](../../captures/premiers-pas-premier-compte.webp "The first account, on first start")

1. Choose the **Server language**. It is also the language of new accounts and of the sign-in screen.
2. Copy the **Setup code**. It is shown at the end of the install and changes each time the server starts. To read it again, on the server's machine:
   - `sudo cat /var/lib/protoflix/setup-code`
   - or, with Docker: `docker compose exec server cat /var/lib/protoflix/setup-code`
3. Give a **Server name**, or keep "ProtoFlix". It is the one your devices and linked servers will see; you can change it later in **Server admin**.
4. Fill in **First name or display name**, **Email address**, then the password (at least 8 characters) and **Confirm password**. Pick an account color if you like.
5. **Create the account**.

The email address is used to sign in: no message is ever sent to it. A password that is too common, too easy to guess or the same as the address is refused.

## The first steps list

Once signed in, the home page shows a line "… more steps to get the most out of ProtoFlix". **See the first steps** opens the list in **Server admin**, on the **Overview**.

![First steps list on the admin overview, account created and library still to add](../../captures/premiers-pas-liste.webp "The first steps list")

It has five steps:

1. **Administrator account created**: already done.
2. **Add your movies and shows**.
3. **Show posters and summaries** (optional): connect TMDB.
4. **Watch on the TV or a phone** (optional).
5. **Invite your household** (optional).

Each step ticks itself once the server sees it done: there is nothing to tick by hand. An optional step can be set aside with **Not now**, and comes back with **Bring back**. The cross hides the list. These choices are kept by this browser. The list goes away once everything is done or set aside.

## Adding your movies and series

In the list, **Add a library** opens the **Libraries** page. Point to the folders that hold your movies and series: ProtoFlix recognizes and sorts them, and never changes your files.

The details (kinds of libraries, folders, scans, TMDB) are in the [libraries guide](library.md).

Without TMDB, ProtoFlix uses the pictures in your folders, or draws its own. TMDB is a free online service that provides posters, summaries and genres; it needs your own key. The **Set up TMDB** step leads to the right place.

## Watching a first film

Once the first scan has found titles, they show on the home page and in **Movies** and **Series**.

1. Open a title to see its page.
2. **Play** starts the film. For a series, the button says which episode it starts.
3. If you stop partway, the button becomes **Resume**, on all your devices.

![A film's page with the Play button](../../captures/premiers-pas-titre.webp "A title's page · Big Buck Bunny © Blender Foundation")

ProtoFlix decides by itself how to serve the file to the device: as it is when the device can read it, converted otherwise. Languages, subtitles and quality are in the [During playback](watching.md) guide.

## Inviting the family

There is no open sign-up: each person arrives through an invitation, and gets their own account, resume points and settings.

1. In the first steps list, **Invite** (or **Server admin**, **Users**, **Invite someone**).
2. Give a name, choose **Adult** or **Child**, then **Create link**.
3. **Copy link** and send it to the person. It works once, for 7 days.

The person opens the link, chooses their password and clicks **Join**. Accounts, their rights and children's limits are explained in [Household accounts](users.md).

## Watching on the TV or a phone

On a TV or a phone, you don't type a password: the device signs in to your account from a browser where you are already signed in. Installing the apps and the details are in the [screens guide](screens.md).

### The TV

1. Install and open the ProtoFlix app on the TV. It shows an 8-character code, for example `ABCD-2345`.
2. On your computer or phone, open **Connect a device** (the list's **Connect a TV** step leads there).
3. Enter the **TV code**, then **Connect**.

The code changes every 10 minutes: if it is refused, copy the one the TV shows now.

![Connect a device page with the TV code field](../../captures/premiers-pas-connecter-tv.webp "Connecting a TV with its code")

### The phone

1. Install the ProtoFlix app on the Android phone.
2. In the browser, open **Account and preferences**, section **Connect a phone**, then **Show the QR code** (the list's **Connect a phone** step leads there).
3. In the app, tap "Scan a QR code" and point it at the code.

The QR code works once, and is replaced after 2 minutes. The **Connect a device** page shows it too. If the page says the browser reaches the server as "localhost", open it again at the server's address on the network (for example `http://192.168.1.20:8097`): the phone cannot reach "localhost".

## What next

- Set each account's rights: [Household accounts](users.md).
- Add other folders or other kinds of media: [the libraries guide](library.md).
- Share with another ProtoFlix server, at a friend's or in the family: [Linking two servers](../operations/federation.md).
