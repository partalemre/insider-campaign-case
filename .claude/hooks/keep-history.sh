#!/bin/sh
# The commit history is part of the delivery and must never be rewritten.
# Reads the tool call as JSON on stdin; exit code 2 stops the command.
# Only what would run is judged: a commit message or a file may name a forbidden command.
input=$(cat)
case $input in *git*|*"gh "*) ;; *) exit 0 ;; esac
printf '%s' "$input" | python3 -I -c '
import json, os, re, sys

LINK = re.compile(r"claude\.ai/code/session_")
HEREDOC = re.compile(r"(?<!<)<<-?[ \t]*([\"\x27]?)(\w+)\1([^\n]*)\n(?:(.*?)\n)?[ \t]*\2(?=[ \t]*(?:\n|\)|$))", re.S)
SKIPPED = {"env", "command", "exec", "time", "timeout", "nohup", "sudo", "xargs", "if", "then", "else", "elif", "while", "until", "do", "!", "{"}
WITH_VALUE = {"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--config-env"}
bodies = []

def keep_body(found):
    bodies.append(found[4] or "")
    return " @body%d@ %s\n" % (len(bodies) - 1, found[3])

def bodies_in(text):
    return [bodies[int(n)] for n in re.findall(r"@body(\d+)@", text) if int(n) < len(bodies)]

def substitution(text, i):
    """The text inside $( ) or backticks that starts at i, and where it ends."""
    if text[i] == "`":
        end = text.find("`", i + 1) % (len(text) + 1)
        return text[i + 1:end], end + 1
    depth, quote, j = 0, "", i + 1
    while j < len(text):
        c = text[j]
        if c == "\\": j += 1
        elif quote: quote = "" if c == quote else quote
        elif c in "\"\x27": quote = c
        elif c in "()":
            depth += 1 if c == "(" else -1
            if not depth: break
        j += 1
    return text[i + 2:j], j + 1

def commands(text):
    """Every command in the text as a list of words, with quotes resolved."""
    found, words, word, quote, i = [], [], None, "", 0
    while i < len(text):
        c = text[i]
        if quote == "\x27" and c != quote: word += c
        elif c == quote: quote = ""
        elif c == "\\":
            word = (word or "") + text[i + 1:i + 2].replace("\n", "") or None
            i += 1
        elif c == "`" or text[i:i + 2] == "$(":
            inner, i = substitution(text, i)
            found += commands(inner)
            word = (word or "") + inner
            continue
        elif quote: word += c
        elif c in "\"\x27": quote, word = c, word or ""
        elif c == "#" and word is None: i = text.find("\n", i) % (len(text) + 1) - 1
        elif c in " \t\n;&|()":
            if word is not None: words.append(word)
            word = None
            if c not in " \t":
                found.append(words)
                words = []
        else: word = (word or "") + c
        i += 1
    return found + [words + ([word] if word is not None else [])]

def has(args, *names, short="", valued=""):
    """True for a long option, also shortened down to the | as git allows, or for a short flag."""
    for a in args:
        if a == "--": return False
        given = a.split("=")[0]
        if any(len(given) >= n.index("|") and n.replace("|", "").startswith(given) for n in names): return True
        flags = re.split("[%s]" % valued, a[1:])[0] if valued else a[1:]
        if re.fullmatch("-[A-Za-z]+", a) and set(flags) & set(short): return True
    return False

def moves_branch(args):
    targets = [a for a in args if not a.startswith("-")]
    if "--" in args or len(targets) != 1 or targets[0] in ("HEAD", "@"): return False
    return has(args, "--so|ft", "--ha|rd", "--mi|xed", "--k|eep", "--me|rge") or bool(
        re.search(r"[~^]|@\{|^[0-9a-f]{7,40}$|^(main|master|ORIG_HEAD|origin/.+)$", targets[0]))

def unsafe_setting(key, value):
    key = key.lower()
    return key == "core.hookspath" or key.endswith(".rebase") and value.lower() not in ("false", "no", "0", "")

def rewrites(action, args):
    plain = [a for a in args if not a.startswith("-")]
    if action == "commit": return has(args, "--am|end", "--no-veri|fy", short="n", valued="mFCctSu")
    if action == "merge": return has(args, "--sq|uash", "--no-veri|fy")
    if action == "pull":
        args = [a for a in args if a not in ("--rebase=false", "--rebase=no")]
        return has(args, "--reb|ase", "--sq|uash", short="r", valued="sXjo")
    if action == "rebase": return args[:1] not in (["--abort"], ["--quit"])
    if action == "reset": return moves_branch(args)
    if action == "branch": return has(args, "--forc|e", short="f", valued="u")
    if action == "checkout": return has(args, short="B", valued="b")
    if action == "switch": return has(args, "--force-c|reate", short="C", valued="c")
    if action == "config": return any(unsafe_setting(k, v) for k, v in zip(plain, plain[1:]))
    if action == "push":
        names = "--forc|e", "--force-w|ith-lease", "--force-i|f-includes", "--mi|rror", "--no-veri|fy"
        return any(a.startswith("+") for a in plain) or has(args, *names, short="f", valued="o")
    return action in ("filter-branch", "filter-repo", "update-ref")

def git_stops(words):
    while words and words[0].startswith("-"):
        key, _, value = "".join(words[1:2]).partition("=")
        if words[0] == "-c" and unsafe_setting(key, value): return True
        words = words[2 if words[0] in WITH_VALUE else 1:]
    if not words: return False
    text = " ".join(words)
    linked = LINK.search(text + "".join(bodies_in(text)))
    return bool(words[0] in ("commit", "merge", "tag") and linked) or rewrites(words[0], words[1:])

def stops(text):
    for words in commands(HEREDOC.sub(keep_body, text)):
        wrapped = False
        while words and (re.match(r"\w+=", words[0]) or words[0] in SKIPPED or wrapped and re.match(r"-|\d", words[0])):
            wrapped, words = True, words[1:]
        name = os.path.basename(words[0]) if words else ""
        if name == "git" and git_stops(words[1:]): return True
        if name == "gh" and " pr merge " in " ".join(words[:6]) + " " and has(words, "--sq|uash", "--reb|ase", short="sr", valued="btFAR"): return True
        if name in ("sh", "bash", "zsh", "eval"):
            if any(stops(t) for t in [w for w in words[1:] if " " in w] + bodies_in(" ".join(words))): return True
    return False

if stops(json.load(sys.stdin).get("tool_input", {}).get("command", "")): sys.exit(2)
'
result=$?
[ $result -eq 0 ] && exit 0
if [ $result -ne 2 ]; then
  echo "Stopped: the history check itself failed (exit $result), so the command was not judged. Show this to the user." >&2
  exit 2
fi
echo "Stopped: this rewrites history, skips the commit check or puts a session link in a commit. Add a new commit instead." >&2
exit 2
