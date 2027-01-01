import { expect, test } from "@playwright/test";
import { perfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// ITM-21: «Ajustar produtos em massa» pela barra de seleção (computador e tablet) ou pelo menu do lote (celular).
test("ajustar produtos em massa: selecionar, abrir o modal, aplicar e ver o resultado", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const celular = perfil(info).celular;
  const email = emailUnico("ajuste.massa", info);
  await cadastrarEmpresa(page, "Ajuste Massa E2E", email, { nome: "Admin Ajuste" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  expect(login.ok()).toBeTruthy();
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const lojas = await (await page.request.get("/v1/lojas", { headers })).json();
  for (const nome of ["Ajuste Um", "Ajuste Dois"]) {
    const r = await page.request.post("/v1/produtos", { headers, data: { nome, custo: "5,00", lojas: [{ loja_id: lojas[0].id, atual: "0" }] } });
    expect(r.ok(), await r.text()).toBeTruthy();
  }

  await page.goto("/itens/produtos");
  await expect(page.getByText("Ajuste Um").first()).toBeVisible();
  if (celular) {
    await page.getByRole("button", { name: "Mais", exact: true }).click();
    await page.getByRole("button", { name: "Selecionar", exact: true }).click();
    const itens = page.getByTestId("produto-lista-item");
    await itens.nth(0).getByRole("checkbox").click();
    await itens.nth(1).getByRole("checkbox").click();
    const acoesLote = page.getByTestId("rodape-tarefa").getByRole("button", { name: "Ações em lote", exact: true });
    await expect(acoesLote).not.toHaveAttribute("aria-disabled", "true");
    await acoesLote.click();
    await page.getByRole("button", { name: "Ajustar produtos", exact: true }).click();
  } else {
    await page.locator("tbody tr").nth(0).getByRole("checkbox").check();
    await page.locator("tbody tr").nth(1).getByRole("checkbox").check();
    await page.getByRole("toolbar", { name: "Ações em massa" }).getByRole("button", { name: "Ajustar produtos", exact: true }).click();
  }
  const dlg = page.getByRole("dialog");
  await expect(dlg).toContainText("2 produtos selecionados");
  const caixa = await dlg.boundingBox();
  expect(caixa && caixa.x >= 0 && caixa.x + caixa.width <= (info.project.use.viewport?.width ?? 1280) + 1).toBeTruthy();
  const aplicar = dlg.getByRole("button", { name: /^Aplicar em 2/ });
  await expect(aplicar).toBeDisabled();
  await dlg.getByLabel("NCM").fill("1234");
  await aplicar.click();
  await expect(dlg.getByText("O NCM tem 8 números.")).toBeVisible();
  await dlg.getByLabel("NCM").fill("2202.10.00");
  await dlg.getByLabel("Emite nota fiscal").selectOption({ label: "Não" });
  await aplicar.click();
  await expect(page.getByText("2 produtos ajustados")).toBeVisible();
  await expect(dlg).toBeHidden();

  const lista = await (await page.request.get("/v1/produtos?q=Ajuste", { headers })).json();
  expect(lista.items).toHaveLength(2);
  for (const it of lista.items) {
    const d = await (await page.request.get(`/v1/produtos/${it.id}`, { headers })).json();
    expect(d.ncm).toBe("22021000");
    expect(d.emite_nota).toBe(false);
  }
});
