// Where the app keeps secrets on this computer, as the user knows it: the
// macOS Keychain, the Windows Credential Manager (internal/app/secrets_*.go).

const ua = typeof navigator !== "undefined" ? navigator.platform || navigator.userAgent : "";

export const isMacOS = /Mac/.test(ua);
export const isWindowsOS = /Win/.test(ua);

/** "Keychain" / "Credential Manager": after "the" or "in the". */
export const secretStore = isMacOS ? "Keychain" : isWindowsOS ? "Credential Manager" : "secret store";

/** "macOS Keychain" / "Windows Credential Manager": the full name. */
export const secretStoreFull = isMacOS ? "macOS Keychain" : isWindowsOS ? "Windows Credential Manager" : "system secret store";

/** The app where a user deletes a saved git password by hand. */
export const credentialsApp = isMacOS ? "Keychain Access" : isWindowsOS ? "Windows Credential Manager" : "your credential helper";

/** "this Mac" / "this PC". */
export const thisComputer = isMacOS ? "this Mac" : "this PC";
