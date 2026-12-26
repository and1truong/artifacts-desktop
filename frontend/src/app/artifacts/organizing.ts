// Changes of folders and collections: what was asked for, then every screen asks
// again, also after a failure, as the state is not what this page thought.

import { listPath, type Router } from "../../lib/router.ts";
import { Organize } from "../../mygo.ts";
import { errorText } from "../context.ts";
import { promptDialog } from "../Dialogs.tsx";
import { showToast } from "../Toasts.tsx";
import { artifactsChanged } from "./data.ts";

/** Whether the change was made; a refusal is shown. */
export async function organize(change: Promise<unknown>): Promise<boolean> {
  try {
    await change;
    return true;
  } catch (error) {
    showToast(errorText(error));
    return false;
  } finally {
    artifactsChanged();
  }
}

/** Asks for a name, makes the folder in parent, 0 for the top, and goes there. */
export async function newFolder(router: Router, parent: number): Promise<void> {
  const name = await promptDialog({ message: "New folder", placeholder: "Name" });
  if (!name?.trim()) return;
  let made = 0;
  if (await organize(Organize.createFolder(parent, name).then((f) => (made = f.id)))) router.navigate(listPath([], made));
}
