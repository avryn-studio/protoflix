<!-- translated from docs/guide/users.md sha256:b49a8efdef27a505e6289d1932f62eace41e3cc4f6db05d1db5ffe2952299055 -->

# Household accounts

Each person in the household has their own account: their list, resume points, history and settings. This guide is for the administrator: inviting someone, choosing what each account can see and do, setting children's limits, helping with a forgotten password, and knowing what each person sees of the others. The exact rules and their reasons are in the [accounts and rights specification](../security/authn-authz.md).

Everything happens in **Server admin**, **Users** page (account menu, top right).

![Users page: accounts on the left, the chosen account's rights on the right, one pending invitation](../../captures/comptes-utilisateurs.webp "The Users page")

## Three kinds of accounts

| Role | What it can do |
|---|---|
| **Admin** | Everything an adult does, plus managing the server: libraries, accounts and rights, invitations, jobs, modules. |
| **Adult** | Watch the libraries opened to them, within their rights; manage their account, their devices and their private library. |
| **Child** | Like an adult, always with an age limit, and without live TV unless you open it. |

There are no profiles under an account: one person, one account, with their own email address and password.

The role is changed at the top of the account's rights, under **Role**. The server's only administrator cannot lose their role: there must always be one.

### The owner account

The account that created the server is marked **Owner**. Only it can change another administrator's account (role, rights, password, two-step sign-in, disabling). Another administrator sees those accounts but cannot change them. Each administrator stays in control of their own account, and of all adult and child accounts.

## Inviting someone

There is no open sign-up: an account starts from an invitation.

1. **Invite someone**, at the top of the page (or **New**, in the **Invitations** section).
2. Type a **Name or email address**: it is a reminder for you, the person will choose their own address.
3. Choose **Adult** or **Child**, then **Create link**.
4. **Copy link** and send it however you like.

![Invitation form open, and a created invitation with its Copy link button](../../captures/comptes-invitation.webp "Creating an invitation")

What to know:

- The link works **once**, for **7 days**. The list says how many days are left.
- The link is shown **only when it is created**. After that, the invitation shows **Link already shown**: revoke it (the cross) and create another.
- An invitation only creates adult or child accounts. For another administrator, invite an adult, then change their **Role**.
- The link uses the address you open ProtoFlix from. If it is a home address (`192.168.…`, `localhost`…), it only works at home, and some phones refuse it. The page tells you so. For a link that works anywhere, turn on the **Welcoming friends and family** module and set the **Public address of the server**.

### Sharing the invitation with a QR code

With the **Welcoming friends and family** module (**Modules** page), each new invitation has a **Share** button: a message ready to send, with the link and your **Welcome word**, and a QR code the person scans with their phone. **Copy the message** puts it on the clipboard.

## What the person sees on arrival

When opening the link, the person sees the server's name and the kind of account offered. They fill in their name, email address and password, then **Join**. Their account is created and they are signed in.

![Invitation page: Create your account, with the fields and the Join button](../../captures/comptes-rejoindre.webp "An invitation page, on the guest's side")

- If the browser is already signed in to another account, the page says so and offers **Sign out and create the account**. The other account stays as it is.
- A link that has expired, been revoked or already used shows **Invitation not found**.
- With the **Welcoming friends and family** module, the person lands on a **Welcome!** page: they measure their connection, then follow the steps for their device (TV, phone, computer). The measured speed then shows under their name in your list, so you can set their quality as well as possible.

## Setting an account's rights

Choose an account in the list: its rights show on the right. Each change applies at once, with no button to confirm.

An invited account starts with all libraries, remote access at original quality and the quick code allowed. Downloads, copies on the phone and private space are closed. A child also starts with the **Under 10** limit and without live TV.

### Libraries

Tap a library to open it to this account or close it. A closed library does not exist for them: not in the lists, not in search.

### Parental controls

**Age limit**: **All ages**, **Under 10**, **Under 12**, **Under 16** or **No limit**. Titles above the limit don't appear, not even in search. A title whose rating is unknown is hidden as soon as a limit is set. A child always has a limit: **No limit** is not offered for them.

Switching an account to **Child** sets the **Under 10** limit, and turns off their remote access and live TV. You can adjust afterwards.

**Live TV**: channels carry no age rating, so the age limit doesn't apply to them. That is why it is off by default for a child.

### Away from home

**Allow remote access** lets them watch from outside your network. **Maximum quality** then caps the remote quality (**Original**, 1080p, 720p or 480p). The server enforces it, not the device.

### My library

Each account can have a private space for its photos, videos and music. You set the **Space allowed** (**None** by default), not the content: you can't see it.

With the Android app, new photos on the phone can be copied there by themselves: **My library** → **Photo backup**, then choose the albums. Nothing is deleted from the phone.

### Sign-in and downloads

- **Allow quick code**: 4 digits instead of the password, chosen by the person on each of their devices. It only works at home, and after 5 mistakes the password is required.
- **Allow downloads**: start downloads to the server, if the **Downloads** module is turned on.
- **Keep titles on their phone**: to watch without a network in the mobile app. A copy leaves the server: off by default.

## Forgotten password

There is no recovery email: a one-time code stands for it.

### For a member

1. In their account's rights, section **Forgotten password**, **Create a code**.
2. The page shows a **Code** and a **Link**, valid for 24 hours. **Copy the message** and send it to the person.
3. They open the link, or go to the sign-in page, **Forgot your password?**, and enter the **Code received**.
4. They choose a new password, then **Save and sign in**.

The code is shown only once; creating another one replaces the first. Their other devices will have to sign in again, and their quick codes are erased.

![Forgotten password section of an account, with the code, the link and the Copy the message button](../../captures/comptes-mot-de-passe-oublie.webp "A code for a forgotten password")

### For the administrator

Your own account doesn't have this section. On the server's machine, run the command with your email address:

- `sudo protoflix account reset-password your@address`
- or, with Docker: `docker compose exec server protoflix account reset-password your@address`

It prints a code and the link to the page where you use it. This code is valid for 30 minutes.

## Two-step sign-in

Everyone can turn it on for their own account, in **My account**, section **Sign-in**, **Two-step sign-in**. It is never required. Signing in with the password then also asks for the 6-digit code from an authenticator app. When the server answers from the Internet, the **Overview** advises you to turn it on for your account.

If someone has lost their phone and their recovery codes, open their account and **Turn off two-step sign-in**: their password will be enough again, and they can turn it back on.

An administrator who came in with their quick code must give their password again to open the admin: the menu shows **Password needed**, then the **Confirm your password** page, **Open server admin**.

## Disabling an account

At the bottom of an account's rights, **Disable this account**, then **Disable**. Its sessions are closed at once; its list, history and files are kept. **Reactivate** opens it again. You can disable neither your own account nor the last administrator.

The page doesn't delete accounts: it disables them.

## What each person sees of the others

- **Private to each account**: "My list", resume points, playback preferences, the private library and devices. Other accounts see none of it, and neither does the administrator. The **Users** page sets rights: it doesn't show what the person watches.
- **What the administrator sees**: the name, the email address, when the account was last used and on which device, the number of libraries opened to it.
- **Playback history** is the exception: in **Now playing**, the **Latest plays** section says who watched what, on which device and when. You set how long it is kept there (**Keep**), and can erase it with **Clear history**. Current plays there also show who is watching what; a file from a private library stays hidden.
- **On a shared device**, the **Who's signing in?** screen shows the name and color of the accounts already used on that device, never their address.

Each person signs out their own devices in **My account**, section **Signed-in devices**. The administrator cannot sign out a device of another account: they can disable the account, which closes all its sessions.

An honest limit: whoever has the server's machine (its disk, its backups) can read this data. Privacy protects from other accounts and from the administrator going through ProtoFlix, not from the person who holds the machine.
