import { provarPergunta } from "./helpers/acesso";
import { expect, test } from "@playwright/test";
import { LIMITE_INFERIOR_TOQUE, medirLayout, aplicarTema } from "./helpers/layout";
import { cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// REG-01: bloco «Regras de venda» na ficha do funcionário, em todos os perfis (toque e mouse).

test("regras de venda: salva, recarrega e cabe em todos os tamanhos", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const ctx = await contextoDoPerfil(browser, info);
  const p = await ctx.newPage();
  const mail = `reg01.${info.project.name}.${Date.now()}@nitrous.test`;
  await cadastrarEmpresa(p, `Regras ${Date.now()}`, mail);
  const login = await p.request.post("/v1/auth/login", { data: { email: mail, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const lojas = await (await p.request.get("/v1/lojas", { headers: h })).json();
  const criado = await p.request.post("/v1/funcionarios", { headers: h, data: { nome: "Vendedor Regras", lojas: [lojas[0].id], acesso: { permitir: false } } });
  expect(criado.ok(), await criado.text()).toBeTruthy();
  const id = (await criado.json()).id as string;

  await p.goto(`/cadastros/funcionarios/${id}`);
  const bloco = p.locator("section.fsec", { has: p.getByRole("heading", { name: "Regras de venda" }) }) // a seção do formulário, não a página;
  await expect(bloco).toBeVisible();
  await bloco.getByLabel("Pedido mínimo (R$)").fill("150,00");
  await bloco.getByLabel("Máximo de parcelas").fill("3");
  await bloco.getByRole("switch", { name: "Preço bloqueado" }).click();
  await bloco.locator("input[type=checkbox]").first().check();

  for (const tema of ["light", "dark"]) {
    await aplicarTema(p, tema);
    for (const width of perfil(info).larguras) {
      await p.setViewportSize({ width, height: info.project.use.viewport?.height ?? 900 });
      const geral = await medirLayout(p, { navegacao: ".asst-nao-existe" });
      expect(geral, geral.join(" | ")).toEqual([]);
      const ruins = await bloco.evaluate((el, { toque, limite }) => {
        const r: string[] = [];
        for (const e of el.querySelectorAll<HTMLElement>("button, input:not([type=checkbox])")) {
          const b = e.getBoundingClientRect();
          if (!b.width || !b.height) continue;
          const nome = (e.getAttribute("aria-label") || e.textContent || e.tagName).trim().slice(0, 30);
          if (toque && b.height <= limite) r.push(`alvo ${Math.round(b.height)}px: ${nome}`);
          if (toque && e.tagName === "INPUT" && parseFloat(getComputedStyle(e).fontSize) < 16) r.push(`fonte < 16px: ${nome}`);
        }
        return r;
      }, { toque: !!info.project.use.hasTouch, limite: LIMITE_INFERIOR_TOQUE });
      expect(ruins, ruins.join("\n")).toEqual([]);
    }
  }

  await provarPergunta(p, () => bloco.getByRole("button", { name: "Salvar regras de venda" }).click(), "Alterar regras", async () => (await p.request.get(`/v1/funcionarios/${id}/regras-venda`, { headers: h })).json());
  await expect(p.getByText("Regras de venda salvas")).toBeVisible();
  await p.reload();
  const depois = p.locator("section.fsec", { has: p.getByRole("heading", { name: "Regras de venda" }) }) // a seção do formulário, não a página;
  await expect(depois.getByLabel("Pedido mínimo (R$)")).toHaveValue("150.00");
  await expect(depois.getByLabel("Máximo de parcelas")).toHaveValue("3");
  await expect(depois.getByRole("switch", { name: "Preço bloqueado" })).toHaveAttribute("aria-checked", "true");
  await expect(depois.locator("input[type=checkbox]").first()).toBeChecked();
  await ctx.close();
});
