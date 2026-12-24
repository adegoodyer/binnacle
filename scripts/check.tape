# The README's recording of `binnacle check`: a config with three mistakes, then the same config without them.
# Run by `task screenshots`, in VHS's container, with the examples copied to /lab.
Output docs/images/check.gif

Set Shell bash
Set FontFamily "JetBrains Mono"
Set FontSize 20
Set Width 1200
Set Height 330
Set Padding 26
Set Theme "Catppuccin Mocha"
Set TypingSpeed 45ms
Set CursorBlink false
Set WindowBar Colorful
Set BorderRadius 10

Hide
Type `cd /lab/config && cp binnacle.yaml good && sed -i 's/- name: Logs/- name: Graphs/; s/tags: \[security\]/tag: [security]/; s#url: https://files.example#url: files.example#' binnacle.yaml && export PS1='$ ' && clear`
Enter
Sleep 500ms
Show

Sleep 500ms
Type "binnacle check binnacle.yaml"
Sleep 400ms
Enter
Sleep 4.5s
Type "# three fixes later"
Sleep 1.2s
Hide
Ctrl+U
Type "cp good binnacle.yaml && clear"
Enter
Sleep 300ms
Show
Type "binnacle check binnacle.yaml"
Sleep 400ms
Enter
Sleep 3s
