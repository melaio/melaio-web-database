// Connection folders when the app runs as a web server: the server keeps no
// folder on a connection, so this browser remembers which folder it is in.
const KEY = "melaio.db.conn-folders";

const read = (): Record<string, string> => {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? "{}");
    return v && typeof v === "object" ? (v as Record<string, string>) : {};
  } catch {
    return {};
  }
};

/** The folder each connection id sits in (absent: outside folders). */
export const connFolders = (): Record<string, string> => read();

/** Puts a connection in a folder ("" takes it out of folders). */
export const setConnFolder = (id: string, folder: string): void => {
  const m = read();
  if (folder) m[id] = folder;
  else delete m[id];
  try {
    localStorage.setItem(KEY, JSON.stringify(m));
  } catch {
    /* private mode: the folder lasts until the tab closes */
  }
};
