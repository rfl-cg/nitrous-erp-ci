import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, apiLogada, emailUnico } from "./helpers/empresa";
import { aplicarTema, verificaLayout, verificaLayoutAssistente } from "./helpers/layout";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// DEMO-01: «Dados de exemplo em um clique». Carregar cria 20 produtos, 10 clientes, 2 fornecedores, 14 vendas e 6 contas pelos services
// dos módulos; carregar de novo não duplica; remover apaga só o que ninguém alterou. O bloco aparece no fim do «Configurar o Nitrous»
// (/configurar) e em Configurações → Gerais. Roda no computador e em todos os perfis de toque (specs `mobile-*`).
// Nenhuma asserção depende da data de hoje: as vendas e contas são relativas a ela, e o que se confere são contagens.
test("dados de exemplo: carrega, não duplica, remove só o que ninguém alterou", async ({ browser, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = perfil(info).toque;
  const ctx = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const p = await ctx.newPage();
  const acionar = (l: ReturnType<typeof p.getByTestId>) => (toque ? l.tap() : l.click());
  const email = emailUnico("demo01", info);
  try {
    await cadastrarEmpresa(p, "Exemplo E2E", email);
    const api = await apiLogada(request, email, { verificarGet: true });

    // 1 · no fim do «Configurar o Nitrous»: nada carregado ainda, e remover está desligado
    await p.goto("/configurar?passo=fim");
    const bloco = p.getByTestId("dados-exemplo");
    await expect(bloco).toBeVisible();
    await expect(p.getByTestId("dex-estado")).toHaveText("Não carregados");
    await expect(p.getByTestId("dex-remover")).toBeDisabled();
    await expect(bloco).toContainText("20 produtos, 10 clientes, 2 fornecedores, 14 vendas, 6 contas");
    for (const tema of ["light", "dark"]) {
      await aplicarTema(p, tema);
      await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
    }
    await aplicarTema(p, "light");

    // 2 · carregar
    await acionar(p.getByTestId("dex-carregar"));
    await expect(p.getByTestId("dex-estado")).toHaveText("Carregados", { timeout: 120_000 });
    await expect(p.getByTestId("dex-conta")).toContainText("20 produtos, 10 clientes, 2 fornecedores, 14 vendas, 6 contas");
    await expect(p.getByTestId("dex-aviso")).toContainText("carregados");
    await expect(p.getByTestId("dex-remover")).toBeEnabled();
    let st = await api.get("/dados-exemplo");
    expect(st.registros).toEqual({ clientes: 10, fornecedores: 2, produtos: 20, vendas: 14, lancamentos: 6 });
    expect(st.completo).toBe(true);
    for (const tema of ["light", "dark"]) {
      await aplicarTema(p, tema);
      await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
    }
    await aplicarTema(p, "light");

    // 3 · o exemplo aparece nas telas dos módulos, e carregar de novo (pela API, a mesma rota do botão) não duplica
    await p.goto("/cadastros/clientes");
    await expect(p.getByText("Mariana Costa (exemplo)").first()).toBeVisible();
    const repetida = await api.post("/dados-exemplo/carregar");
    expect(repetida.ja_existiam).toBe(52);
    expect(repetida.criados).toEqual({ clientes: 0, fornecedores: 0, produtos: 0, vendas: 0, lancamentos: 0 });

    // 4 · a pessoa mexe num cliente de exemplo (inativa): ele deixa de ser exemplo e a remoção o deixa em paz
    const lista = await api.get("/clientes?q=Mariana");
    const mariana = (lista.items as { id: string; nome: string }[]).find((c) => c.nome.startsWith("Mariana Costa"));
    expect(mariana, "cliente de exemplo na lista").toBeTruthy();
    await api.post("/clientes/acoes-em-massa", { ids: [mariana!.id], acao: "inativar" });

    // 5 · em Configurações → Gerais: o mesmo bloco, já carregado; remover pede confirmação
    await p.goto("/configuracoes/gerais");
    const gerais = p.getByTestId("gerais-dados-exemplo");
    await expect(gerais).toBeVisible();
    await expect(gerais.getByTestId("dex-estado")).toHaveText("Carregados");
    await verificaLayout(p, { minimo: toque ? 44 : 0, formularios: true });
    await acionar(gerais.getByTestId("dex-remover"));
    const dialogo = p.getByRole("dialog");
    await expect(dialogo).toContainText("Remover os dados de exemplo?");
    await acionar(dialogo.getByRole("button", { name: "Cancelar" }));
    await expect(dialogo).toBeHidden();
    expect((await api.get("/dados-exemplo")).registros.produtos).toBe(20); // cancelar não apaga nada

    await acionar(gerais.getByTestId("dex-remover"));
    await dialogo.getByRole("button", { name: "Remover dados de exemplo" }).click();
    await expect(gerais.getByTestId("dex-estado")).toHaveText("Não carregados", { timeout: 120_000 });
    await expect(gerais.getByTestId("dex-aviso")).toContainText("Removidos");
    await expect(gerais.getByTestId("dex-aviso")).toContainText("Mantidos por terem sido alterados: 1 cliente");
    st = await api.get("/dados-exemplo");
    expect(st.registros).toEqual({ clientes: 0, fornecedores: 0, produtos: 0, vendas: 0, lancamentos: 0 });
    expect(st.carregado).toBe(false);
    for (const tema of ["light", "dark"]) {
      await aplicarTema(p, tema);
      await verificaLayout(p, { minimo: toque ? 44 : 0, formularios: true });
    }
    await aplicarTema(p, "light");

    // 6 · só o cliente editado sobrou (inativo, porque a pessoa o inativou); o resto do exemplo saiu
    const depois = await api.get("/clientes?ativo=false");
    const nomes = ((depois.items ?? []) as { nome: string }[]).map((c) => c.nome);
    expect(nomes.filter((n) => n.includes("(exemplo)"))).toEqual(["Mariana Costa (exemplo)"]);
  } finally {
    await ctx.close();
  }
});
