// Plugin core — entry point, UI bootstrap, and request dispatch.

import { handleReadRequest } from "./read-handlers";
import { handleWriteRequest } from "./write-handlers";
import { handleTypedRequest } from "./typed-tools";
import { handleLintRequest } from "./lint-handler";
import { runUserCode } from "./exec-runtime";

const EXEC_SETTING_KEY = "execEnabled";

// use_figma is on unless the user unticked "Allow code execution" in the plugin window.
let execEnabled = true;

const sendStatus = () => {
  figma.ui.postMessage({
    type: "plugin-status",
    payload: {
      fileName: figma.root.name,
      selectionCount: figma.currentPage.selection.length,
      execEnabled,
    },
  });
};

// Scripts share the per-call context, so they run one at a time.
let execQueue: Promise<unknown> = Promise.resolve();

const runExclusive = <T>(job: () => Promise<T>): Promise<T> => {
  const run = execQueue.then(job, job);
  execQueue = run.catch(() => {});
  return run;
};

const handleRequest = async (request: any) => {
  try {
    if (request.type === "use_figma") {
      await execSettingLoaded;
      if (!execEnabled)
        throw new Error(
          'Code execution is turned off in the Figma MCP Go plugin window ("Allow code execution"). ' +
            "Ask the user to tick it, or use the typed tools instead.",
        );
      const code = request.params && request.params.code;
      if (typeof code !== "string" || code.trim() === "") throw new Error("code is required");
      return {
        type: request.type,
        requestId: request.requestId,
        data: await runExclusive(() => runUserCode(code)),
      };
    }
    // Writes share use_figma's queue: the typed tools run the $fig engine under a call context.
    const result =
      (await handleReadRequest(request)) ??
      (await handleLintRequest(request)) ??
      (await runExclusive(async () => (await handleTypedRequest(request)) ?? (await handleWriteRequest(request))));
    if (result === null)
      throw new Error(`Unknown request type: ${request.type}`);
    return result;
  } catch (error) {
    return {
      type: request.type,
      requestId: request.requestId,
      error: error instanceof Error ? error.message : String(error),
    };
  }
};

figma.showUI(__html__, { width: 320, height: 224 });
sendStatus();

// use_figma waits for this, so a saved "off" holds from the plugin's first moment.
const execSettingLoaded = figma.clientStorage
  .getAsync(EXEC_SETTING_KEY)
  .then((stored) => {
    if (typeof stored === "boolean") execEnabled = stored;
  })
  .catch(() => {})
  .then(sendStatus);

figma.on("selectionchange", () => {
  sendStatus();
});

figma.ui.onmessage = async (message) => {
  if (message.type === "ui-ready") {
    sendStatus();
    return;
  }
  if (message.type === "set-exec-enabled") {
    execEnabled = !!message.enabled;
    sendStatus();
    await figma.clientStorage.setAsync(EXEC_SETTING_KEY, execEnabled).catch(() => {});
    return;
  }
  if (message.type === "server-request") {
    const response = await handleRequest(message.payload);
    try {
      figma.ui.postMessage(response);
    } catch (err) {
      figma.ui.postMessage({
        type: response.type,
        requestId: response.requestId,
        error: err instanceof Error ? err.message : String(err),
      });
    }
  }
};
