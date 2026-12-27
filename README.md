# Kojelauta for Linux

![Logo](icons/kojelauta.png)

Live gauges and car condition for My Summer Car and My Winter Car, on your PC and on your phone. *Kojelauta* is Finnish for dashboard.

- **Drive:** speed, engine speed, gear, fuel, engine temperature, seatbelt
- **Car condition:** the wear of every part, worst first, with fluids and filters
- **You:** thirst, hunger, stress, bladder, fatigue, dirtiness and money

It also installs MSCLoader, the mod loader that both games need, without Wine and without its Windows installer.

Unofficial and not made by Amistech Games. Everything stays on your PC and in your home network.

**Status:** tested with a stand-in game that runs the real mod, and with the real MSCLoader files. It has not been tried with the real games
yet. Reports are welcome, best with a car report from the Setup page.

![Dashboard](docs/dashboard.png)

![Setup](docs/setup.png)

![On the phone](docs/phone.png)

The pictures show made-up data.

## Install and uninstall

**Install or update**

```sh
curl -fsSL https://github.com/DarkNight0186/kojelauta-linux/releases/latest/download/get.sh | sh
```

**Uninstall**

```sh
curl -fsSL https://github.com/DarkNight0186/kojelauta-linux/releases/latest/download/get.sh | sh -s -- --uninstall
```

No root is needed. Uninstalling also removes the Kojelauta mod from your games. MSCLoader stays there, and your settings stay in `~/.config/kojelauta`.

You can also download `kojelauta-linux.tar.gz` from the releases, unpack it and run `./install.sh`. It copies one program to `~/.local/bin` and adds a
menu entry.

## Set up

Start **Kojelauta** from the application menu and open **Setup**.

1. Press **Set up** next to your game. It installs MSCLoader and the Kojelauta mod. Games are found through Steam; for others there are
   **Search for games** and **Choose folder…**.
2. Copy the launch option. In Steam, right-click the game, choose **Properties** and paste it into **Launch Options**. Without it, Proton uses its own
   `winhttp.dll` and no mods load:

   ```
   WINEDLLOVERRIDES="winhttp=n,b" %command%
   ```
3. Scan the QR code with your phone. It opens a page in the browser; there is no app to install.

Then start the game and load your save. MSCLoader shows itself in the main menu; if it does not, start the game once more.

Keep the window open while you play; you can minimise it. Closing it stops the program. **F11** or a double click on the gauges shows only them, for a second
screen.

If the page does not open on the phone, allow TCP port 8808 in the firewall. Phone and PC must be in the same network.

## If something is missing

- **The title says that the launch option is missing:** the game runs, but was started without the line from step 2.
- **A gauge is empty or wrong:** the names of some values, mostly for Winter Car, come from the source of other mods and could not be checked in the
  game. Sit in that car with the engine running and press **Save car report**. It lists every number the game keeps for the car.
- **BepInEx, MelonLoader or MWCLoader is installed:** MSCLoader does not work next to them. Remove them first.

## How it works

The mod (`mod/`, C#) runs in the game. It only reads: it never changes the car, the save or anything else. One file works in both games. It sends its
values to `127.0.0.1:47800` on the same PC, where the program (`app/`, Go) receives them. The window (`window/`, C and GTK 4) is a small program inside the
main one, which starts it and tells it what to show. The phone gets a page from port 8808.

**Set up** does what MSCLoader's own installer does: it unpacks MSCLoader into the game folder and fills in its config. It downloads MSCLoader 1.4.2
from its [official page](https://github.com/piotrulos/MSCModLoader/releases) and checks its SHA-256 before it touches the game. After that, MSCLoader
updates itself in the game. To switch it off, delete `winhttp.dll` from the game folder.

The window needs GTK 4, which nearly every desktop has. Without it the same controls open in your browser. `kojelauta run --headless` starts
the program without a window.

## Security

- The link in the QR code contains a key. Without it, nobody in the network sees anything, and with it they only see the gauges. To make a new link, close
  Kojelauta and delete `~/.config/kojelauta/key`.
- The setup only opens on the PC itself, and other websites cannot press its buttons.
- The connection to the phone is not encrypted. Use it in a network you trust.

## Build

`./build.sh`, then `./install.sh`. It needs Go, a C compiler and the development files of GTK 4. The mod is already built; `mod/build.sh` makes it again
with `mono-mcs` and [mono/reference-assemblies](https://github.com/mono/reference-assemblies).

Tests: `cd app && go test .`, `tests/e2e.sh` with a stand-in game, and `tests/window.sh` for the window on a virtual screen.

## Licence

GPL-3.0, see `LICENSE`. The mod and the program contain AI generated code. Details about what they use are in `THIRD-PARTY.txt`.
