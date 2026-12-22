import { expect, test, type Browser, type TestInfo } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, entrar, SENHA } from "./helpers/empresa";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// UX-41: Estoque › Situações no toque. Quem só tem `estoque.auxiliares.ver` não vê «Subir/Descer» (o servidor recusaria a ordem) e, no
// computador, a linha não é arrastável; com `estoque.auxiliares.editar` os botões voltam e reordenam. Vale para os perfis de toque e para
// o computador; a asserção usa `perfil(info)` e a janela, não o nome do perfil.

async function comoUsuario<T>(browser: Browser, info: TestInfo, email: string, fn: (p: import("@playwright/test").Page) => Promise<T>) {
  const ctx = await contextoDoPerfil(browser, info);
  try {
    const p = await ctx.newPage();
    await entrar(p, email, { aguardarSaida: true });
    return await fn(p);
  } finally {
    await ctx.close();
  }
}

test("Estoque › Situações: só leitura não vê Subir/Descer nem arrasta; quem edita reordena", async ({ page, browser }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const p = perfil(info);
  const sufixo = `${info.project.name}.${Date.now().toString(36)}`;
  const admin = `ux41.admin.${sufixo}@nitrous.test`;
  const leitor = `ux41.ver.${sufixo}@nitrous.test`;
  const editor = `ux41.edita.${sufixo}@nitrous.test`;
  await cadastrarEmpresa(page, "Situações Só Leitura", admin, { nome: "Admin Leitura" });
  const api = await apiLogada(page.request, admin, { verificarGet: true });

  const lojaId = (await api.get("/lojas"))[0].id as string;
  const nomesCriados = ["Ordem UX41 A", "Ordem UX41 B"];
  for (const nome of nomesCriados) await api.post("/situacoes-compra", { nome, cor: "cinza", lancamento: "nao" });
  const grupoVer = (await api.post("/grupos-acesso", { nome: "UX41 só vê", permissoes: ["estoque.auxiliares.ver"] })).id as string;
  const grupoEdita = (await api.post("/grupos-acesso", { nome: "UX41 edita", permissoes: ["estoque.auxiliares.ver", "estoque.auxiliares.editar"] })).id as string;
  await api.post("/funcionarios", { nome: "Leitor UX41", email: leitor, lojas: [lojaId], acesso: { permitir: true, grupo_id: grupoVer, senha: SENHA } });
  await api.post("/funcionarios", { nome: "Editor UX41", email: editor, lojas: [lojaId], acesso: { permitir: true, grupo_id: grupoEdita, senha: SENHA } });

  const abrir = async (pg: import("@playwright/test").Page) => {
    await pg.goto("/estoque/auxiliares");
    const linhas = pg.locator(p.celular ? ".lista-cartao" : "tbody tr");
    await expect(linhas.filter({ hasText: nomesCriados[1]! })).toBeVisible();
    return linhas;
  };
  const botoesDeOrdem = (pg: import("@playwright/test").Page) => pg.getByRole("button", { name: /^(Subir|Descer) / });

  // ---- só leitura: nenhum botão de ordem no toque; no computador a linha não é arrastável ----
  await comoUsuario(browser, info, leitor, async (pg) => {
    const linhas = await abrir(pg);
    await expect(botoesDeOrdem(pg)).toHaveCount(0);
    await expect(pg.getByRole("button", { name: /^Editar / })).toHaveCount(0);
    if (!p.toque) await expect(linhas.filter({ hasText: nomesCriados[0]! })).toHaveAttribute("draggable", "false");
  });

  // ---- com a permissão de editar: os dois botões voltam no toque e a ordem muda e persiste ----
  await comoUsuario(browser, info, editor, async (pg) => {
    let linhas = await abrir(pg);
    const nomes = async () =>
      (await linhas.evaluateAll((els) => els.map((el) => el.querySelector('button[aria-label^="Editar "]')?.getAttribute("aria-label") ?? ""))).map((n) => n.replace("Editar ", ""));
    const antes = await nomes();
    const a = nomesCriados[0]!;
    const b = nomesCriados[1]!;
    expect(antes.indexOf(a)).toBeLessThan(antes.indexOf(b));
    const esperada = antes.map((n) => (n === a ? b : n === b ? a : n));
    if (p.toque) {
      await expect(pg.getByRole("button", { name: `Subir ${a}` })).toBeVisible();
      await pg.getByRole("button", { name: `Descer ${a}` }).click();
    } else {
      await expect(linhas.filter({ hasText: a })).toHaveAttribute("draggable", "true");
      await linhas.filter({ hasText: b }).dragTo(linhas.filter({ hasText: a }));
    }
    await expect.poll(nomes).toEqual(esperada);
    linhas = await abrir(pg);
    await expect.poll(nomes).toEqual(esperada);
  });
});
