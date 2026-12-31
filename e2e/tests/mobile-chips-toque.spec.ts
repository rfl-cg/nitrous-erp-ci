import { expect, test, type Page } from "@playwright/test";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// UX-28: os chips de filtro rápido (`.quick .q`) têm alvo de toque de 44 px no celular e no tablet, sem rolagem lateral;
// no computador seguem com 30 px (styles.css). Roda no computador e em todos os perfis de toque; o perfil vem da janela e do toque.

const run = Date.now().toString(36);
const ALTURA_DESKTOP = 30;

const TELAS = [
  { rota: "/cadastros/clientes", grupo: "Situação financeira" },
  { rota: "/itens/produtos", grupo: "Situação do estoque" },
  { rota: "/estoque/compras-produtos", grupo: "Situação" },
];

async function alturasDosChips(page: Page, grupo: string, seletor = ".q, .cp-chip") {
  const chips = page.getByRole("group", { name: grupo, exact: true }).locator(seletor);
  await expect(chips.first()).toBeVisible();
  return chips.evaluateAll((els) => els.map((el) => el.getBoundingClientRect().height));
}

test("chips de filtro rápido: 44 px no toque, 30 px no computador, sem rolagem lateral", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque, celular, largura } = perfil(info);
  const email = emailUnico("chips.toque", info);
  await cadastrarEmpresa(page, `Chips Toque E2E ${info.project.name} ${run}`, email, { nome: "Admin Chips" });

  for (const { rota, grupo } of TELAS) {
    await page.goto(rota);
    const pilulasCelular = celular && rota === "/itens/produtos";
    if (pilulasCelular) await page.getByRole("button", { name: "Exibir em lista", exact: true }).click();
    // CEL-04: no celular os atalhos de clientes são as pílulas da lista de agenda
    const alturas = await alturasDosChips(page, rota === "/cadastros/clientes" && perfil(info).celular ? "Filtro rápido" : grupo, pilulasCelular ? ".cp-chip" : ".q, .cp-chip");
    expect(alturas.length, `${rota}: chips`).toBeGreaterThan(0);
    if (toque) {
      await expect(page.locator("html")).toHaveAttribute("data-ui", /^(celular|tablet)$/);
      for (const h of alturas) conferirAlturaDeToque(h, `${rota} em ${largura} px: chip com alvo de toque de 44 px`);
      await semRolagemLateral(page, { referencia: "janela", repetir: true, mensagem: `${rota} em ${largura} px: rolagem lateral` });
    } else {
      await expect(page.locator("html")).toHaveAttribute("data-ui", "desktop");
      for (const h of alturas) expect(Math.abs(h - ALTURA_DESKTOP), `${rota} no computador: chip com ${h} px (esperado ${ALTURA_DESKTOP})`).toBeLessThanOrEqual(1);
    }
  }
});
