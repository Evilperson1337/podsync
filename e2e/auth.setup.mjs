import { expect, test as setup } from "@playwright/test";

import { AUTH_FILE, readState } from "./support/fixture.mjs";

setup("sign in through the real sign-in page", async ({ page }) => {
  const state = readState();
  await page.goto(`${state.baseURL}/login.html?next=%2Fapp%2F`);
  await page.getByLabel("Username").fill("admin");
  await page.getByLabel("Password").fill(state.password);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page).toHaveURL(/\/app\/(?:\?.*)?$/);
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await page.context().storageState({ path: AUTH_FILE });
});
