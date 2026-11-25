// exportAsync with a deadline. Figma renders exports only while its window is on screen:
// with the window minimized or covered by other windows exportAsync never settles.

const EXPORT_TIMEOUT_MS = 20000;

export const exportWithTimeout = (node: any, settings: any, timeoutMs = EXPORT_TIMEOUT_MS): Promise<Uint8Array> =>
  new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      reject(
        new Error(
          `Export of "${node.name}" (${node.id}) did not finish in ${Math.round(timeoutMs / 1000)}s. ` +
            "Figma renders exports only while its window is on screen: un-minimize the Figma window, bring it in front of other windows, and retry.",
        ),
      );
    }, timeoutMs);
    node.exportAsync(settings).then(
      (bytes: Uint8Array) => {
        clearTimeout(timer);
        resolve(bytes);
      },
      (err: any) => {
        clearTimeout(timer);
        reject(err);
      },
    );
  });
