import { execSync } from "node:child_process";

// The plugin's build, compared with the server's on connect: VERSION from the environment (a
// release), else dev+<git short sha>, +dirty with uncommitted changes — as the server names a
// local build.
export const pluginVersion = (): string => {
  if (process.env.VERSION) return process.env.VERSION;
  const git = (args: string) => execSync(`git ${args}`, { encoding: "utf-8", stdio: ["ignore", "pipe", "ignore"] }).trim();
  try {
    const sha = git("rev-parse HEAD").slice(0, 7);
    return `dev+${sha}${git("status --porcelain") ? "+dirty" : ""}`;
  } catch {
    return "dev";
  }
};
