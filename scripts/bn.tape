# The terminal guide's recording of bn: a search, the next matches, the other tab and a link.
# Run by `task screenshots`, in VHS's container, with the examples copied to /lab.
Output docs/images/bn.gif

Set Shell bash
Set FontFamily "JetBrains Mono"
Set FontSize 18
Set Width 1500
Set Height 680
Set Padding 26
Set Theme "Catppuccin Mocha"
Set TypingSpeed 45ms
Set CursorBlink false
Set WindowBar Colorful
Set BorderRadius 10

Hide
Type `ln -s /usr/local/bin/binnacle /usr/local/bin/bn; export BINNACLE_CLI_CONFIG=/lab/cli.yaml PS1='$ ' && clear`
Enter
Sleep 500ms
Show

Sleep 500ms
Type "bn"
Sleep 400ms
Enter
Sleep 2s
Type@120ms "undo"
Sleep 2.2s
Tab
Sleep 1.8s
Ctrl+U
Type@90ms "branch delete"
Sleep 2s
Ctrl+Right
Sleep 2s
Ctrl+U
Type@90ms "ledger prod"
Sleep 3s
