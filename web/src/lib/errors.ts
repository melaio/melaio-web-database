// Turns raw errors (git stderr, HTTP codes, Wails binding failures, Claude
// CLI output) into a short human sentence, a hint on what to do, and a stable
// code ("E-PUSH-REJECTED") the user can quote when reporting a problem.

import { credentialsApp, secretStoreFull, thisComputer } from "./secretStore";

export interface HumanError {
  code: string;
  title: string; // one short sentence
  hint?: string; // what to do about it
  steps?: string[]; // how to fix it, in order (`code` in backticks)
  fix?: FixTarget; // where in Melaio to fix it
  raw: string; // the original message, for "Details"
}

/** A screen that fixes the problem (the error box links to it). */
export type FixTarget = "forge" | "providers" | "ocr" | "git" | "vault" | "network";

/** The error's own message, untouched. */
export function errRaw(e: unknown): string {
  if (e instanceof Error) return e.message;
  if (typeof e === "object" && e && "message" in e) return String((e as { message: unknown }).message);
  return String(e);
}

type Str = string | ((m: RegExpMatchArray) => string);
type Rule = { code: string; re: RegExp; title: Str; hint?: Str; steps?: string[] | ((m: RegExpMatchArray) => string[]); fix?: FixTarget };

/** The git / forge host named in a message ("git@gitlab.acme.io:x" → "gitlab.acme.io"). */
const hostOf = (m: RegExpMatchArray) => (m.input ?? "").match(/(?:@|https?:\/\/|host\s+|lookup\s+)([a-z0-9.-]+\.[a-z]{2,})/i)?.[1];
/** For commands to run ("<your-git-host>" when the message doesn't say). */
const hostIn = (m: RegExpMatchArray) => hostOf(m) ?? "<your-git-host>";
/** For sentences ("the server" when the message doesn't say). */
const hostName = (m: RegExpMatchArray) => hostOf(m) ?? "the server";
/** Which AI CLI a message is about. */
const cliIn = (m: RegExpMatchArray) => (/Cursor CLI|cursor-agent/i.test(m.input ?? "") ? "Cursor CLI" : /\bopencode\b/i.test(m.input ?? "") ? "OpenCode" : /Antigravity/i.test(m.input ?? "") ? "Antigravity CLI"
  : /codex/i.test(m.input ?? "") ? "Codex" : /grok/i.test(m.input ?? "") ? "Grok Build" : /\bocr\b|open-code-review/i.test(m.input ?? "") ? "Open Code Review" : "Claude Code");
const INSTALL: Record<string, string> = {
  "Claude Code": "npm install -g @anthropic-ai/claude-code",
  Codex: "npm install -g @openai/codex",
  "Grok Build": "curl -fsSL https://x.ai/cli/install.sh | bash",
  "Cursor CLI": "curl https://cursor.com/install -fsS | bash",
  "Antigravity CLI": "curl -fsSL https://antigravity.google/cli/install.sh | bash",
  OpenCode: "curl -fsSL https://opencode.ai/install | bash",
  "Open Code Review": "npm install -g @alibaba-group/open-code-review",
};
/** Each CLI's executable, for `which`. */
const BIN: Record<string, string> = { "Claude Code": "claude", Codex: "codex", "Grok Build": "grok", "Cursor CLI": "cursor-agent", "Antigravity CLI": "agy", OpenCode: "opencode", "Open Code Review": "ocr" };
/** The install step: a command as code, a pointer to the docs as it is. */
const installStep = (cli: string) => (INSTALL[cli].startsWith("see ") ? `Install it: ${INSTALL[cli]}.` : `Install it: \`${INSTALL[cli]}\`.`);

/** Keep the provider's reset information in the readable error, including a reset on a later line. */
function limitHint(m: RegExpMatchArray): string {
  const raw = m.input ?? "";
  const next = "To keep working now, switch to another AI provider.";
  const epoch = raw.match(/\|(\d{10})\b/);
  if (epoch) {
    const reset = new Date(Number(epoch[1]) * 1000);
    const when = reset.toLocaleString(undefined, { weekday: "short", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
    return `Resets ${when}. ${next}`;
  }
  // Only the sentence that says it, without its full stop ("… 3:05 PM." would end in "..").
  const said = (re: RegExp) => {
    const s = raw.match(re)?.[0]?.split(/\.\s/)[0]?.trim();
    if (s === undefined) return undefined;
    let end = s.length; // its full stops off, with a loop: /\.+$/ backtracks on a long run of dots
    while (end > 0 && s[end - 1] === ".") end--;
    return s.slice(0, end);
  };
  const reset = said(/\bresets?\s+[^\r\n|]+/i);
  if (reset) return `The limit ${reset}. ${next}`;
  const wait = said(/\btry again (?:in|at)\s+[^\r\n|]+/i);
  if (wait) return `${wait[0].toUpperCase() + wait.slice(1)}. ${next}`;
  return `The provider didn't say when the limit resets. ${next}`;
}

/** The AI hit its plan's limit or ran out of credit: it waits for a reset, or the account is topped up. */
const OUT_OF_USAGE = /usage limit|hit (?:your|the) (?:[\w-]+ )?limit|\b(?:weekly|daily|monthly|session|\d+-hour) limit|limit reached|out of (?:tokens|credits)|credit balance|insufficient (?:funds|balance|quota|credits?)|billing|payment required|\b402\b/i;
export const aiOutOfUsage = (msg?: string) => !!msg && OUT_OF_USAGE.test(msg);

const RULES: Rule[] = [
  // The UI and the core are out of step (only a half-finished update in a real install).
  { code: "E-APP-OUTDATED", re: /unknown bound method name '?(?:[\w.]+\.)?(\w+)'?/i,
    title: (m) => (import.meta.env.DEV ? `The running backend doesn't have “${m[1]}” yet` : "Melaio needs a restart to finish updating"),
    hint: import.meta.env.DEV ? "The UI is newer than the running backend — restart wails3 dev (or rebuild the app)." : "Quit and reopen Melaio. If it keeps happening, install the latest version again." },
  // Attachments in AI composers: the message already says what to do.
  { code: "E-ATTACH", re: /couldn't attach|attachments per message|attach it again|too large to attach|text attachments are limited|(?:is empty\.$)/i, title: (m) => (m.input ?? "").replace(/^Error:\s*/, "") },
  { code: "E-CANCELED", re: /context canceled|\bcanceled\b|\bcancelled\b/i, title: "Stopped." },
  { code: "E-NO-FORGE", re: /not linked to a forge host/i, title: "This repository isn't linked to GitLab or GitHub", hint: "Add a host in Settings → Forge hosts." },
  { code: "E-REPO-GONE", re: /repository not found — open it again/i, title: "The repository was moved or removed", hint: "Open it again from the start screen." },
  { code: "E-NOT-REPO", re: /not (?:inside )?a git repository/i, title: "That folder isn't a git repository", hint: "Pick the folder that contains .git." },
  { code: "E-REVIEW-GONE", re: /review not found/i, title: "This review is no longer loaded", hint: "Reopen the merge request." },
  // Translate (P30): Google's keyless endpoint refuses for its own reasons — it isn't an AI provider's plan or the network.
  { code: "E-TRANSLATE", re: /Google Translate (?:is asking this Mac to slow down|is having trouble|answered \d+)|Google Translate's answer isn't/i,
    title: "Google Translate can't answer right now", hint: "Try again in a moment." },
  // A team run that can't close yet (CrewRun.unmerged): a worker's work isn't on the team's branch. Before the git rules —
  // its text mentions a conflict, but there is none in the checkout.
  { code: "E-CREW-LEFT", re: /work that isn't on the team's branch yet/i,
    title: "Part of the team's work isn't on its branch yet", hint: "Your checkout has no conflict. Ask the Lead to review and integrate that worker's work, or discard the run." },

  // Git
  // Permissions: on the remote (protected refs, roles) and on this Mac (file owners).
  { code: "E-GIT-PROTECTED-FORCE", re: /not allowed to force push|force push(?:es)? (?:is|are) not allowed|Cannot force-push to this branch|GH006.*force|denying non-fast-forward|non-fast-forwards? .*(?:denied|not allowed)/i,
    title: "The remote refuses force pushes to this branch", hint: "It's protected: rewritten commits can't replace the pushed ones.",
    steps: ["Keep the pushed history: undo the rewrite (Git tools → Undo), then push normally.", "Or push the rewritten commits to a new branch and open a merge request.", "Only a Maintainer can allow force pushes (GitLab: Settings → Repository → Protected branches)."] },
  { code: "E-GIT-PROTECTED", re: /GH006|protected branch|pre-receive hook declined|not allowed to push code to protected|GH013|repository rule violations|push declined due to repository rule/i,
    title: (m) => { const b = (m.input ?? "").match(/refs\/heads\/([\w./-]+?)\.?(?:\s|$)|\]\s+([\w./-]+)\s+->/); return `${b?.[1] ?? b?.[2] ?? "This branch"} is protected on the remote`; },
    hint: "Your role can't push to it directly.",
    steps: ["Push your commits to a new branch (Switch branch → type a new name → it keeps your commits), then open a merge request.", "Or ask a Maintainer to push or merge it for you.", "Melaio marks protected branches once it can read your role — see Git tools."] },
  { code: "E-GIT-TAG-DENIED", re: /not allowed to create (?:this )?tag|protected tag|You are not allowed to (?:delete|update) (?:this )?tag|cannot (?:create|delete) tag/i,
    title: "You can't create or change that tag on the remote", hint: "Tags matching it are protected — usually release tags only Maintainers push.",
    steps: ["Keep the tag local, or use a name outside the protected pattern.", "Ask a Maintainer to push the release tag."] },
  { code: "E-GIT-DELETE-DENIED", re: /(?:not allowed to delete|cannot delete) (?:the |a )?(?:protected |default )?branch|refusing to delete the current branch|deletion of the current branch prohibited/i,
    title: "That branch can't be deleted", hint: "It's the default or a protected branch, or the one checked out on the remote.",
    steps: ["Delete it only here (not on origin), or ask a Maintainer."] },
  { code: "E-GIT-READ-ONLY", re: /read-only role|You are not allowed to push code to this project|You are not allowed to push|not allowed to (?:push|write)|write access .* not granted|Permission to [\w./-]+ denied to/i,
    title: "Your account can only read this project", hint: "Pushing needs write access (GitLab: Developer, GitHub: Write).",
    steps: ["Ask a maintainer for Developer / Write access.", "Or fork the project and push to your fork.", "Using a token for HTTPS? It needs write_repository (GitLab) or repo (GitHub)."], fix: "forge" },
  { code: "E-GIT-DUBIOUS", re: /detected dubious ownership|unsafe repository|safe\.directory/i,
    title: "Git refuses this folder: it belongs to another user", hint: "Git's safety check for folders owned by someone else.",
    steps: [(`Trust it: \`git config --global --add safe.directory "<the project folder>"\`.`), "Or give it back to your user: `sudo chown -R $(whoami) <the project folder>`.", "Reopen the project."] },
  { code: "E-GIT-FS-PERM", re: /insufficient permission for adding an object|unable to (?:create|write|unlink|open)[^\n]*Permission denied|(?:cannot|could not) (?:open|lock|write)[^\n]*Permission denied|Operation not permitted|Read-only file system|\.git\/[^\n]*: Permission denied/i,
    title: "Git can't write to this repository on your Mac", hint: "Files in .git belong to another user (often after a `sudo git …`) or the disk is read-only.",
    steps: ["In the project folder run `sudo chown -R $(whoami) .git` (and the working files if needed).", "On a network share or mounted image: copy the project to your disk.", "Then try again — Melaio re-checks when you reopen the tool."] },
  { code: "E-GIT-LFS-MISSING", re: /git-lfs[^\n]*(?:not found|command not found)|'lfs' is not a git command|This repository is configured for Git LFS but 'git-lfs' was not found/i,
    title: "Git LFS isn't installed", hint: "This repository keeps large files in LFS.",
    steps: ["Install it: `brew install git-lfs`.", "Run `git lfs install` once.", "Then Git tools → Submodules & LFS → Pull files."] },
  { code: "E-GIT-LFS-DENIED", re: /LFS: .*(?:403|Authorization error|access denied)|batch response: .*(?:403|denied|Authentication)/i,
    title: "The LFS server refused to send or accept large files", hint: "Your account or token can't use LFS on this project.",
    steps: ["Check you have at least read (download) or write (upload) access to the project.", "Tokens over HTTPS need read_repository / write_repository (GitLab) or repo (GitHub).", "Some servers turn LFS off per project — ask a maintainer."] },
  { code: "E-GIT-SUBMODULE", re: /clone of '[^']+' into submodule path '([^']+)' failed|Fetched in submodule path '([^']+)', but it did not contain|Unable to fetch in submodule path/i,
    title: (m) => `Couldn't get submodule ${m[1] ?? m[2] ?? ""}`.trim(), hint: "It lives in another repository your account may not be able to read.",
    steps: ["Open the submodule's URL (in .gitmodules) in the browser with the same account.", "Ask for access to that repository, or check its SSH/HTTPS address.", "Then Git tools → Submodules & LFS → Update all."] },
  { code: "E-GIT-SHALLOW", re: /shallow (?:update|file|repository|clone)|--unshallow|object not found - no match for id|remote did not send all necessary objects/i,
    title: "Part of the history isn't here (shallow clone)", hint: "Fetch the full history first.",
    steps: ["Git tools → Bisect or Rearrange → Fetch the full history (or run `git fetch --unshallow`).", "Try again."] },
  { code: "E-GIT-OP-IN-PROGRESS", re: /(?:cherry-pick|revert|rebase|merge|am|bisect) (?:is )?already in progress|rebase-merge directory already exists|You have not concluded your (?:merge|cherry-pick)|there is no merge to abort|You are in the middle of/i,
    title: "Another git operation is still in progress", hint: "Finish or abort it first — the banner at the top of the project has the buttons.",
    steps: ["Git tools → Conflicts: resolve, then Continue — or Abort to go back.", "A bisect? Git tools → Bisect → Stop bisecting."] },
  { code: "E-MR-DIRTY", re: /you have uncommitted changes — commit or stash them first/i,
    title: "Commit or stash your changes first", hint: "Switching branches needs a clean working tree. Tick “Stash my changes first” and Melaio stashes them — pop them when you're done." },
  { code: "E-BRANCH-NAME", re: /"([^"]*)" is not a valid branch name/i, title: (m) => `“${m[1]}” isn't a valid branch name`,
    hint: "Branch names can't contain spaces, “..”, “~”, “^”, “:”, “?”, “*”, “[” or “\\”, and can't end with “/”, “.” or “.lock”." },
  { code: "E-PICK-MERGE", re: /is a merge commit — cherry-picking it isn't supported/i, title: "Merge commits can't be cherry-picked here", hint: "Uncheck it in the commit list, or clone with “Merge the MR branch”." },
  { code: "E-GIT-UNSTAGED", re: /You have unstaged changes|Your index contains uncommitted changes|cannot (?:rebase|pull with rebase|cherry-pick|revert): You have/i,
    title: "Commit or stash your changes first", hint: "This operation needs a clean working tree.",
    steps: ["Git tools → Stashes → Stash now (bring them back after with Pop).", "Or commit them."] },
  { code: "E-PUSH-REJECTED", re: /push rejected|\[rejected\]|non-fast-forward|fetch first|stale info/i,
    title: "The remote has commits you don't have", hint: "Sync first, then push again. After amending a pushed commit, use force push (with lease)." },
  { code: "E-NOTHING-TO-COMMIT", re: /nothing (?:added )?to commit|working tree is clean/i, title: "Nothing to commit", hint: "Save or stage a change first." },
  { code: "E-EMPTY-MESSAGE", re: /commit message is empty/i, title: "The commit message is empty" },
  { code: "E-DIRTY-TREE", re: /would be overwritten|local changes|commit your changes or stash|please commit or stash/i,
    title: "You have uncommitted changes that would be lost", hint: "Commit or stash them first (Stash & switch does it for you)." },
  { code: "E-MERGE-CONFLICT", re: /\bCONFLICT \(|[Mm]erge conflict|[Uu]nmerged paths|[Yy]ou need to resolve/, title: "There are merge conflicts", hint: "Resolve them in the working tree, then try again." },
  { code: "E-FILE-CHANGED", re: /changed on disk since you opened it|was deleted on disk/i,
    title: "The file changed on disk after you opened it", hint: "Reload it, or overwrite if your version is the one to keep." },
  { code: "E-GIT-REF", re: /pathspec .* did not match|unknown revision|bad revision|invalid reference|couldn't find remote ref|not a valid object name|invalid object name|ambiguous argument/i,
    title: "That branch or commit doesn't exist here", hint: "Sync to fetch it from the remote." },
  { code: "E-EXISTS", re: /already exists/i, title: (m) => tidy(m.input ?? "It already exists") },
  { code: "E-GIT-MISSING", re: /git: executable file not found|invalid active developer path|xcrun: error/i,
    title: "Git isn't installed on this Mac", hint: "Install the command line tools, then restart Melaio.",
    steps: ["Run `xcode-select --install` in Terminal (or `brew install git`).", "Restart Melaio.", "If git lives somewhere unusual, set its path in Settings → Git."], fix: "git" },
  { code: "E-GIT-HOSTKEY", re: /Host key verification failed|REMOTE HOST IDENTIFICATION HAS CHANGED/i,
    title: (m) => (hostOf(m) ? `Git doesn't trust ${hostOf(m)}'s SSH host key yet` : "Git doesn't trust the server's SSH host key yet"), hint: "Connect once from a terminal and accept the key.",
    steps: (m) => [`Run \`ssh -T git@${hostIn(m)}\` in the terminal and answer “yes” — compare the fingerprint with the one your git host publishes.`,
      `If it says the key has CHANGED and your admin confirms a new server: \`ssh-keygen -R ${hostIn(m)}\`, then connect again.`, "Try the git action again."] },
  { code: "E-GIT-SSH-KEY", re: /Permission denied \(publickey|no supported authentication methods|sign_and_send_pubkey/i,
    title: (m) => `${hostOf(m) ?? "The git server"} refused your SSH key`, hint: "The key isn't loaded, or it isn't added to your account.",
    steps: (m) => ["Check a key is loaded: `ssh-add -l` (empty? `ssh-add --apple-use-keychain ~/.ssh/id_ed25519`).",
      "Add the public key (`~/.ssh/id_ed25519.pub`) in your GitLab / GitHub profile → SSH keys.",
      `Test it: \`ssh -T git@${hostIn(m)}\` should greet you by name.`,
      "No SSH key? Switch the remote to HTTPS (`git remote set-url origin https://…`) and sign in with a token."] },
  { code: "E-GIT-SSH-PORT", re: /ssh: connect to host (\S+) port (\d+): (?:Connection refused|Operation timed out|Network is unreachable|No route to host)|kex_exchange_identification/i,
    title: (m) => `Can't reach ${m[1] ?? hostName(m)} over SSH${m[2] ? " (port " + m[2] + ")" : ""}`, hint: "A VPN, firewall or proxy is in the way.",
    steps: ["Connect the VPN if the server is on the company network.", "Networks that block port 22: GitHub also answers on `ssh.github.com` port 443; or use HTTPS with a token.", "Check the address: `git remote -v`."], fix: "network" },
  { code: "E-GIT-SSL", re: /SSL certificate problem|server certificate verification failed|unable to get local issuer|self.signed certificate/i,
    title: "Git doesn't trust the server's certificate", hint: "Usually a company certificate authority that git doesn't know.",
    steps: ["Get your company's root certificate (.pem) from IT.", "Run `git config --global http.sslCAInfo /path/to/company-ca.pem`.", "Don't turn off SSL verification — it hides real attacks too."] },
  { code: "E-GIT-PROXY", re: /\b407\b|proxy authentication required|Could not resolve proxy|proxy CONNECT aborted/i,
    title: "A proxy blocked git", hint: "Git needs the proxy's address and sign-in.",
    steps: ["Ask IT for the proxy address.", "Run `git config --global http.proxy http://user@proxy.example:8080`.", "Or connect without the proxy (VPN / another network) and try again."], fix: "network" },
  { code: "E-GIT-REPO-ACCESS", re: /Repository not found|does not appear to be a git repository|The project you were looking for could not be found|remote: Not Found/i,
    title: "The remote repository wasn't found — or you can't see it", hint: "Wrong address, or your account has no access.",
    steps: ["Check the address: `git remote -v`.", "Open the project in the browser with the same account — if it 404s there too, ask for access.", "With HTTPS, the saved credentials may belong to another account: remove them in Keychain Access (search the host name)."] },
  { code: "E-GIT-HTTP-403", re: /The requested URL returned error: 403|remote: You are not allowed to push|protected branch/i,
    title: "The server didn't let you push there", hint: "No write access, a read-only token, or a protected branch.",
    steps: ["Protected branch? Push a new branch and open a merge request instead.", "Using a token for git over HTTPS? It needs write_repository (GitLab) or repo (GitHub).", "Ask a maintainer for Developer / Write access."] },
  { code: "E-GIT-AUTH", re: /could not read (?:Username|Password)|Authentication failed|HTTP Basic: Access denied|terminal prompts disabled|invalid credentials/i,
    title: (m) => `Git couldn't sign in to ${hostName(m)}`, hint: `Melaio's git uses ${thisComputer === "this Mac" ? "your Mac" : "your PC"}'s git sign-in (SSH keys or saved HTTPS credentials), not the API token.`,
    steps: (m) => [`Run \`git fetch\` in the project's terminal: git asks for what's missing and the answer is saved.`,
      `HTTPS: sign in with a personal access token as the password (GitLab: read_repository + write_repository; GitHub: repo). Git saves it in the ${secretStoreFull}.`,
      `An old password saved? Delete the \`${hostIn(m)}\` entry in ${credentialsApp}, then fetch again.`,
      "Or use SSH: add your key to the account and set the remote to the git@ address."] },
  { code: "E-GIT-LOCK", re: /index\.lock|Unable to create .*\.lock/i, title: "Another git process is using this repository", hint: "Wait for it to finish (or remove .git/index.lock if nothing is running)." },
  { code: "E-PATH", re: /outside the repository|refusing to write inside \.git|invalid path/i, title: "That path is outside the repository" },

  // Forge (GitLab / GitHub)
  // Open Code Review's key lives in its own config, not in Melaio's providers.
  { code: "E-OCR-KEY", re: /Open Code Review[\s\S]*(invalid x-api-key|invalid api key|incorrect api key|api key not valid|authentication_error|invalid_api_key)/i,
    title: "Open Code Review's provider rejected its API key", hint: "OCR uses its own key from ~/.opencodereview/config.json, not Melaio's AI providers.",
    steps: ["Open OCR settings below and choose Configure provider & key to enter a valid key for the selected provider.", "If api_key_cmd supplies the key, update the credential it reads (for example, its Keychain entry).", "Return to Reviewers, refresh status and press Test now. Then retry the review, or switch to AI native."], fix: "ocr" },
  // An AI provider's key (checked before the forge's 401).
  { code: "E-AI-KEY", re: /invalid x-api-key|invalid api key|incorrect api key|api key not valid|authentication_error|invalid_api_key/i,
    title: "The AI provider rejected the API key", hint: "The key is wrong, revoked or for another provider.",
    steps: ["Create a new key in the provider's console (DeepSeek, OpenRouter, xAI…).", "Paste it in Settings → AI providers → the account's ✎ → API key.", "Press Test on that account."], fix: "providers" },
  { code: "E-SSO", re: /SAML|single sign.on|organization .* enforcement/i,
    title: "Your organization requires single sign-on for this token", hint: "Authorize the token for the organization.",
    steps: ["GitHub → Settings → Developer settings → your token → Configure SSO → Authorize the organization.", "Try again."], fix: "forge" },
  { code: "E-TOKEN", re: /token rejected|\b401\b|unauthorized|bad credentials/i, title: "The access token was rejected", hint: "It expired, was revoked, or was pasted incompletely.",
    steps: ["Create a new token — GitLab: scopes api, read_repository, write_repository; GitHub: repo and read:org.", "Settings → Forge hosts → the host → replace the token (it's checked before saving).", "Set an expiry reminder: tokens that expire silently are the usual cause."], fix: "forge" },
  { code: "E-FORBIDDEN", re: /access denied|\b403\b|forbidden/i, title: "You don't have permission for this", hint: "The token may be missing a scope, or your role can't do this.",
    steps: ["GitLab needs the api scope for merge requests and comments; GitHub needs repo.", "Approving or merging may need a Maintainer / Write role in that project.", "Update the token in Settings → Forge hosts."], fix: "forge" },
  { code: "E-NOT-FOUND", re: /not found \(404\)|\b404\b/i, title: "Not found on the server", hint: "Check the project path and that the token can see it." },
  { code: "E-FORGE-VALIDATION", re: /\b422\b|validation failed|unprocessable/i, title: "The server refused the request", hint: "See Details — often the MR already exists or the branch isn't pushed." },
  { code: "E-UNSUPPORTED", re: /not supported by this forge/i, title: "This forge doesn't support that" },

  // Network
  { code: "E-AI-LOCAL", re: /(?:localhost|127\.0\.0\.1):(11434|1234)\b.*(?:refused|reset|no such)|(?:refused|reset).*(?:localhost|127\.0\.0\.1):(11434|1234)\b/i,
    title: (m) => ((m[1] ?? m[2]) === "1234" ? "LM Studio's server isn't running" : "Ollama isn't running"), hint: "The local model server has to be started first.",
    steps: (m) => ((m[1] ?? m[2]) === "1234"
      ? ["Open LM Studio → Developer → Start server (port 1234).", "Load a model there.", "Press Test on the LM Studio account in Settings → AI providers."]
      : ["Start it: open the Ollama app, or run `ollama serve`.", "Pull a model if you haven't: `ollama pull qwen2.5-coder`.", "Press Test on the Ollama account in Settings → AI providers."]), fix: "providers" },
  { code: "E-NETWORK", re: /could not resolve host|no such host|network is unreachable|connection refused|connection reset|ECONNREFUSED|ENOTFOUND|dial tcp|Failed to fetch|TLS handshake/i,
    title: (m) => `Can't reach ${hostName(m)}`, hint: "Network, VPN or the address.",
    steps: ["Company GitLab or a private endpoint? Connect the VPN.", "Open the host's address in the browser — if it doesn't load there either, it's the network.", "Check the URL in Settings → Forge hosts (or the provider's base URL)."], fix: "network" },

  // AI (Claude Code / OpenCodeReview)
  { code: "E-CLAUDE-MISSING", re: /executable file not found|command not found|(?:claude|codex|grok|ocr).*no such file|is not installed|CLI is not available/i,
    title: (m) => `${cliIn(m)} isn't installed, or Melaio can't find it`, hint: "Melaio runs the CLI you already use; it has to be on this Mac.",
    steps: (m) => [installStep(cliIn(m)), "Installed with nvm / asdf / a custom prefix? Quit and reopen Melaio so it picks up your shell's PATH.",
      "Still not found: run `which " + BIN[cliIn(m)] + "` in Terminal and set that path in Settings → AI providers."], fix: "providers" },
  // The CLI started and signed in, then the provider's answer stream ended early.
  { code: "E-AI-STREAM", re: /stream disconnected before completion|stream closed before response\.completed|error sending request for url/i,
    title: (m) => `${cliIn(m)} lost the connection to its provider mid-answer`, hint: "The CLI runs, so this isn't the install — the answer stream was cut before it finished.",
    steps: ["Run the same request once in Terminal. If it fails there too, it's the account, the model or the network — not Melaio.", "Behind a proxy or VPN? Export it in ~/.zshrc (HTTPS_PROXY / NO_PROXY) and reopen Melaio; a proxy that buffers the stream causes exactly this.", "Company TLS inspection? Point NODE_EXTRA_CA_CERTS at the company's CA in ~/.zshrc too.", "Installed with Homebrew? The cask lags behind: `brew upgrade --cask codex` (or `claude-code`), then press Test.", "On a custom provider: its base URL must be the API root (…/v1), not a website or a login page."], fix: "providers" },
  { code: "E-AI-LOGIN", re: /not logged in|please run \/login|OAuth token|login required|authentication required|credentials? (?:not found|expired)|refresh token/i,
    title: (m) => `${cliIn(m)} isn't signed in on this account`, hint: "The sign-in expired or was never done for this account.",
    steps: ["Settings → AI providers → the account → Sign in (Melaio opens the sign-in page for that account only).", "Or use an API key for that account instead of a sign-in.", "Press Test to check it."], fix: "providers" },
  { code: "E-AI-MODEL", re: /model[^\n]{0,40}(?:not found|does not exist|not available|unknown)|model_not_found|invalid model/i,
    title: "That model isn't available on this account", hint: "The name is wrong, retired, or not in your plan.",
    steps: ["Settings → AI providers → the account → check its model list.", "Pick another model for the agent or the review (Agents → the agent → Model).", "Local models: `ollama list` shows what is installed."], fix: "providers" },
  { code: "E-AI-CONTEXT", re: /prompt is too long|context (?:length|window)|maximum context|too many tokens/i,
    title: "Too much for the model to read at once", hint: "Narrow the request: fewer files, a smaller diff, or a model with a larger context." },
  { code: "E-AI-LIMIT", re: /rate.?limit|\b429\b|usage limit|hit (?:your|the) (?:[\w-]+ )?limit|\b(?:weekly|daily|monthly|session|\d+-hour) limit|limit reached|overloaded|\b529\b/i, title: "The AI provider hit its usage limit", hint: limitHint },
  { code: "E-THREAD-GONE", re: /no rollout found|thread\/resume failed|session of this conversation can't be resumed/i,
    title: "The AI session of this conversation can't be resumed", hint: "Melaio left it: the next message starts a new session that carries a digest of this conversation.",
    steps: ["Send your message again.", "Still failing? Check the account in Settings → AI providers (sign-in, its home folder)."], fix: "providers" },
  { code: "E-AI-BILLING", re: /credit balance|insufficient (?:funds|balance|quota)|billing|payment required|\b402\b/i, title: "The AI account is out of credit", hint: "Top up the account, or switch to another one.",
    steps: ["Add credit in the provider's console.", "Or pick another account for the assistant / review in Settings → AI providers."], fix: "providers" },
  { code: "E-AI-TURNS", re: /max(?:imum)? turns/i, title: "The AI ran out of steps before finishing", hint: "Ask for something smaller, or split the request." },
  { code: "E-AI-STOPPED", re: /stopped after \d+ turns before finishing|ended without a result/i, title: "The AI stopped before finishing", hint: "Run it again in smaller parts — in the chat, /plan splits a task into steps." },
  { code: "E-TIMEOUT", re: /context deadline exceeded|timed? ?out|i\/o timeout/i,
    title: "It took too long and was stopped", hint: "Try again; if it keeps happening, check your network or narrow the request." },
  { code: "E-NOT-IMPLEMENTED", re: /not implemented/i, title: "This isn't available yet" },
];

// The Database tool (errors of api.db* calls carry scope "db"): the database's own codes, never git's or the forge's.
/** The SSH host a tunnel goes through ("signing in to Prod bastion for the tunnel: …"), else the address ssh named. */
const viaOf = (m: RegExpMatchArray, addr?: string) => (m.input ?? "").match(/signing in to (.+?) for the tunnel/)?.[1] ?? addr ?? "the SSH host";
/** host:port a database dial named ("dial tcp 10.0.0.5:5432: …"). */
const dialOf = (m: RegExpMatchArray) => (m.input ?? "").match(/dial tcp ([^\s:]+:\d+|\[[^\]]+\]:\d+)/)?.[1];
const DB_RULES: Rule[] = [
  { code: "E-APP-OUTDATED", re: /unknown bound method name/i, title: "Melaio needs a restart to finish updating", hint: "Quit and reopen Melaio." },
  { code: "E-DB-CANCELED", re: /context canceled|\bcanceled\b|\bcancelled\b/i, title: "Stopped." },
  // Through an SSH host (the tunnel)
  { code: "E-DB-TUNNEL-GONE", re: /SSH host this connection goes through is no longer in the vault/i,
    title: "The SSH host this connection goes through was removed", hint: "Edit the connection and pick another SSH host, or connect directly." },
  { code: "E-DB-SSH-UNREACHABLE", re: /ssh: connect to host (\S+) port (\d+): ([^\n]+)|kex_exchange_identification|Connection closed by remote host/i,
    title: (m) => `Can't reach the SSH host ${viaOf(m, m[1])}${m[1] ? ` (${m[1]}, port ${m[2]})` : ""}`, hint: "The database connection goes through this SSH host, and it doesn't answer — a VPN, a firewall, or a wrong address or port.",
    steps: (m) => ["Connect the VPN if the SSH host is on a private network.", `Check its address and port in SSH › Hosts${m[1] ? ` — try \`ssh -p ${m[2]} ${m[1]}\` in a terminal` : ""}.`, "Some networks block SSH ports other than 22: try another network."], fix: "vault" },
  { code: "E-DB-SSH-HOSTKEY", re: /Host key verification failed|REMOTE HOST IDENTIFICATION HAS CHANGED/i,
    title: (m) => `The SSH host key of ${viaOf(m)} isn't trusted`, hint: "Connect to it once from SSH › Hosts (or a terminal) and accept its key.", fix: "vault" },
  { code: "E-DB-SSH-AUTH", re: /Permission denied \((?:publickey|password|keyboard)|no supported authentication methods|Too many authentication failures|for the tunnel:[^\n]*(?:auth|password)/i,
    title: (m) => `${viaOf(m)} refused the sign-in for the tunnel`, hint: "The key or password saved for that SSH host isn't accepted.",
    steps: ["Open the SSH host in SSH › Hosts and connect to it — fix its key or password there.", "Then connect the database again."], fix: "vault" },
  { code: "E-DB-FORWARD-DENIED", re: /doesn't allow port forwarding|administratively prohibited/i,
    title: (m) => tidy(m.input ?? ""), hint: "Its sshd has AllowTcpForwarding off — ask its admin to allow it." },
  { code: "E-DB-TUNNEL-TARGET", re: /the SSH host (\S+) couldn't reach (\S+) \(([^)]*)\)/i,
    title: (m) => `${m[1]} can't reach the database at ${m[2]}`, hint: (m) => `It said: ${m[3]}. The host and port are as the SSH host sees them: localhost when the database runs on it, otherwise its address on that network (an RDS endpoint, a private IP).`,
    steps: ["Edit the connection: fix Host and Port.", "Check the database listens on that address (not only 127.0.0.1) and that the SSH host's firewall lets it through."] },
  // Signing in to the database
  { code: "E-DB-AUTH", re: /password authentication failed|Access denied for user|authentication failed|auth(?:entication)? error|AUTHENTICATION_FAILED|Code: 516|SCRAM|no pg_hba\.conf entry/i,
    title: "The database refused the user or password", hint: "Check them in the connection — or, for PostgreSQL, that pg_hba.conf lets this user in from where you connect.",
    steps: ["Edit the connection: re-type the password (it's in the Keychain).", "MongoDB: the user may live in another database — add authSource=admin to the parameters."] },
  { code: "E-DB-NO-DATABASE", re: /database "([^"]+)" does not exist|Unknown database '([^']+)'|UNKNOWN_DATABASE|Code: 81\b/i,
    title: (m) => `The database ${m[1] ?? m[2] ?? ""} doesn't exist on the server`.replace(/\s+/g, " "), hint: "Edit the connection: leave Database empty, or pick one listed by Test connection." },
  // Reaching the database (before TLS: with sslmode=prefer a wrong port fails the TLS attempt too, and that isn't the cause)
  { code: "E-DB-DNS", re: /no such host|could not resolve|server misbehaving/i,
    title: (m) => `The database host ${(m.input ?? "").match(/lookup ([^\s:]+)/)?.[1] ?? ""} isn't known`.replace(/\s+/g, " "), hint: "Check the host name — or connect the VPN when it's an internal name." },
  { code: "E-DB-REFUSED", re: /connection refused|ECONNREFUSED/i,
    title: (m) => `Nothing answers at ${dialOf(m) ?? "the database's address"}`, hint: "The database isn't running there, or listens on another port.",
    steps: ["Check Host and Port in the connection.", "Behind a firewall or only reachable from a server? Connect through an SSH host."] },
  { code: "E-DB-TIMEOUT", re: /i\/o timeout|timed? ?out|deadline exceeded|server selection timeout/i,
    title: (m) => `The database at ${dialOf(m) ?? "that address"} doesn't answer`, hint: "A firewall or VPN is in the way, or the address or port is wrong.",
    steps: ["Check Host and Port in the connection.", "Connect the VPN if the database is on a private network.", "Not reachable from your Mac? Connect through an SSH host that can reach it."] },
  // Only what really says TLS doesn't match: "server refused TLS connection" alone is sslmode=prefer falling back to plain.
  { code: "E-DB-TLS", re: /x509|certificate|SSL is not enabled|server does not support SSL|requires? (?:SSL|TLS)|SSL (?:connection )?is required|TLS requested|insecure transport|sslmode|first record does not look like a TLS handshake|tls: (?:handshake failure|protocol version|bad record MAC|unrecognized name|unsupported)/i,
    title: "The TLS / SSL settings don't match the server", hint: "The server wants TLS and the connection doesn't use it — or the other way round. Or the port belongs to another service.",
    steps: ["Check the Port first: another service answering there looks like a TLS mismatch too.", "Edit the connection and open its TLS / SSL page.", "PostgreSQL: SSL mode Default (prefer) works with and without TLS; require or disable forces one.", "MySQL: TLS true, or skip-verify for a self-signed certificate.", "ClickHouse: Use TLS with port 9440; MongoDB: TLS / SSL On."] },
  { code: "E-DB-RESET", re: /connection reset|broken pipe|unexpected EOF|\bEOF\b|server closed the connection/i,
    title: "The database server closed the connection", hint: "Often a port that belongs to another service, TLS settings that don't match, a proxy in between, or the server restarting." },
  { code: "E-DB-TOO-MANY", re: /too many connections|remaining connection slots|TOO_MANY_SIMULTANEOUS/i, title: "The database has no free connections", hint: "Close some query tabs (each holds a session), or try later." },
  // SQLite
  { code: "E-DB-SQLITE-FILE", re: /unable to open database file|not a database|file is (?:encrypted|not a database)/i, title: "The SQLite file can't be opened", hint: "Check the file path, and that it is an SQLite database you can read." },
  { code: "E-DB-SQLITE-LOCKED", re: /database is locked|SQLITE_BUSY/i, title: "The SQLite file is locked by another program", hint: "Close the other app using it (or its open transaction), then try again." },
  // Working with the data
  { code: "E-DB-ROW-GONE", re: /isn't there as shown anymore/i, title: (m) => tidy(m.input ?? "") },
  { code: "E-DB-READ-ONLY", re: /read-only transaction|read only|super_read_only|READONLY/i, title: "The database (or this user) is read-only", hint: "Connect to the primary, or with a user that can write." },
  { code: "E-DB-PERMISSION", re: /permission denied|command denied|not authorized on|Not enough privileges|ACCESS_DENIED|insufficient privilege/i,
    title: "Your database user isn't allowed to do this", hint: (m) => tidy(m.input ?? "") },
  { code: "E-DB-FORBIDDEN", re: /\bforbidden\b/i,
    title: "Your role doesn't allow this on this connection", hint: "An admin grants it in Administration → Roles: the connection, its databases and the function (browse, query…)." },
  { code: "E-DB-NO-TABLE", re: /relation "[^"]+" does not exist|Table '[^']+' doesn't exist|no such table|UNKNOWN_TABLE|ns not found/i,
    title: (m) => tidy(m.input ?? ""), hint: "It was renamed or dropped — refresh the tree." },
  { code: "E-DB-SYNTAX", re: /syntax error|SYNTAX_ERROR|You have an error in your SQL syntax/i, title: (m) => tidy(m.input ?? ""), hint: "Check the statement near the place named." },
];

/** Drops command prefixes and noise: "git push: exit status 1: fatal: x" → "x". */
function tidy(raw: string): string {
  let s = raw.replace(/\x1b\[[0-9;]*m/g, "").trim();
  s = s.replace(/^(?:git [\w-]+|claude|ocr):\s*/i, "").replace(/exit status \d+:?\s*/gi, "").replace(/^(?:fatal|error):\s*/i, "");
  const first = s.split("\n").map((l) => l.trim()).find(Boolean) ?? s;
  const t = first.length > 160 ? first.slice(0, 157) + "…" : first;
  return t ? t[0].toUpperCase() + t.slice(1) : "Something went wrong";
}

export function humanize(e: unknown): HumanError {
  const raw = errRaw(e);
  const db = typeof e === "object" && !!e && (e as { scope?: string }).scope === "db";
  for (const r of db ? DB_RULES : RULES) {
    const m = raw.match(r.re);
    if (!m) continue;
    const title = typeof r.title === "function" ? r.title(m) : r.title;
    const hint = typeof r.hint === "function" ? r.hint(m) : r.hint;
    const steps = typeof r.steps === "function" ? r.steps(m) : r.steps;
    return { code: r.code, title, hint, steps, fix: r.fix, raw };
  }
  return { code: db ? "E-DB" : "E-UNKNOWN", title: tidy(raw), raw };
}

/** One line for inline error boxes: "Title. Hint". */
export function errText(e: unknown): string {
  const h = humanize(e);
  const t = /[.!?…]$/.test(h.title) ? h.title : h.title + ".";
  return `${t}${h.hint ? " " + h.hint : ""}`;
}
