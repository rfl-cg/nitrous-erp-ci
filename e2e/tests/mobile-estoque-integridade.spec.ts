import { expect, test } from "@playwright/test";
import { sqlNoBanco } from "./helpers/banco";
import { semRolagemLateral, aplicarTema, LARGURAS_COMPLETAS, semEstouroEmTodas } from "./helpers/layout";
import { cadastrarEmpresa, emailUnico, entrar, SENHA } from "./helpers/empresa";
import { salvarAjuste } from "./helpers/estoque-celular";
import { TEMPO } from "./helpers/tempos";
import { abrirColunas } from "./helpers/relatorios";

// EST-03 — Integridade do estoque: a diferença aparece, «Gerar ajuste» abre o ajuste comum já preenchido e, depois de salvo, o
// diagnóstico fecha. A diferença só nasce adulterando o saldo no banco: com E2E_DB (nome do banco da pilha; E2E_PG_CONTAINER troca o
// container, padrão nitrous-dev-postgres-1) o teste faz isso por docker exec. Sem ela, a resposta do relatório é trocada por linhas
// de mentira (page.route) e o teste confere o botão, o endereço do ajuste, as colunas de id escondidas e os avisos de loja e permissão.

test("EST-03 integridade do estoque: diferença, Gerar ajuste e ajuste salvo", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  try {
    const email = emailUnico("est03", test.info());
    await cadastrarEmpresa(page, "Integridade EST03", email, { nome: "Admin EST03" });
    const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
    const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
    const me = await (await page.request.get("/v1/auth/me", { headers })).json();
    const prod = await page.request.post("/v1/produtos", { headers, data: { nome: "Arroz EST03", custo: "10,00", lojas: [{ loja_id: me.loja_atual.id, minimo: "1", atual: "8" }] } });
    expect(prod.ok(), await prod.text()).toBeTruthy();
    const arroz = await prod.json();

    // Estoque íntegro: nenhuma linha
    await page.goto("/relatorios/estoque/integridade-estoque");
    await expect(page.getByRole("heading", { name: "Integridade do estoque", exact: true })).toBeVisible();
    await expect(page.getByTestId("rel-cartoes")).toContainText("Com divergência");
    await expect(page.getByTestId("gerar-ajuste")).toHaveCount(0);

    const banco = sqlNoBanco(`UPDATE item_lojas SET atual = 99 WHERE item_id = '${arroz.id}'`);
    if (banco) {
      await page.reload();
      await expect(page.getByTestId("rel-tabela")).toContainText("Arroz EST03");
      await expect(page.getByTestId("rel-tabela")).toContainText("Saldo do cadastro diferente");
      await expect(page.getByTestId("rel-tabela")).not.toContainText(arroz.id); // as colunas de id não aparecem
      // sem estouro horizontal com a tabela cheia, nos dois temas
      for (const tema of ["light", "dark"]) {
        await aplicarTema(page, tema);
        await semRolagemLateral(page, { referencia: "janela", repetir: true, mensagem: `Estouro horizontal (${tema})` });
      }
      await page.getByTestId("gerar-ajuste").first().click();
      await expect(page).toHaveURL(/\/estoque\/ajustes\/novo/);
      await expect(page.getByLabel("Observações")).toHaveValue(/Correção de integridade/);
      expect(page.url()).toContain("integridade=1");
      await expect(page.getByText("Arroz EST03")).toBeVisible();
      const cel = (page.viewportSize()?.width ?? 1200) < 768;
      await salvarAjuste(page, cel);
      await expect(page).toHaveURL(/\/estoque\/ajustes$/);
      await page.goto("/relatorios/estoque/integridade-estoque");
      await expect(page.getByTestId("rel-cartoes")).toContainText("Com divergência");
      await expect(page.getByTestId("gerar-ajuste")).toHaveCount(0);
      await expect(page.getByText("Arroz EST03")).toHaveCount(0); // sem diferença a tabela nem existe
    }

    if (!banco) {
      // A resposta real é aproveitada (colunas de verdade); só as linhas são trocadas: uma na loja atual, uma em outra loja
      const lojaAtual = me.loja_atual.id as string;
      const outraLoja = "00000000-0000-4000-8000-000000000001";
      await page.route("**/v1/relatorios/integridade-estoque*", async (route) => {
        const real = await route.fetch();
        const corpo = await real.json();
        const b = corpo.blocos[0];
        const linha = (loja: string, produto: string, ajuste: string) =>
          b.colunas.map((c: { id: string }) => ({ item_id: arroz.id, loja_id: loja, ajuste, produto, problema: "Saldo do cadastro diferente da soma dos movimentos", codigo: "1", loja: "Loja", saldo_cadastro: "99", soma_movimentos: "5", diferenca: "94" })[c.id] ?? "");
        b.linhas = [linha(lojaAtual, "Arroz stub atual", "-94.000"), linha(outraLoja, "Arroz stub outra", "3.000")];
        corpo.total = 2;
        await route.fulfill({ response: real, json: corpo });
      });
      await page.goto("/relatorios/estoque/integridade-estoque");
      const tabela = page.getByTestId("rel-tabela");
      await expect(tabela).toContainText("Arroz stub atual");
      await expect(tabela).not.toContainText(arroz.id);
      await expect(tabela.getByRole("columnheader", { name: "Id do produto" })).toHaveCount(0);
      await abrirColunas(page);
      await expect(page.getByTestId("rel-colunas-painel")).not.toContainText("Id do produto");
      await expect(page.getByTestId("rel-colunas-painel")).not.toContainText("Id da loja");
      await page.keyboard.press("Escape");
      const botao = page.getByTestId("gerar-ajuste");
      await expect(botao).toHaveCount(1);
      const href = (await botao.getAttribute("href")) ?? "";
      const q = new URL(href, "http://x").searchParams;
      expect([q.get("item"), q.get("tipo"), q.get("qtd"), q.get("integridade")]).toEqual([arroz.id, "saida", "94", "1"]);
      await expect(tabela).toContainText("Selecione esta loja");

      // Sem permissão de ajustar: o botão some e aparece o aviso
      const grupo = await page.request.post("/v1/grupos-acesso", { headers, data: { nome: "Só leitura EST03", permissoes: ["relatorios.estoque.ver", "itens.produtos.ver"] } });
      expect(grupo.ok(), await grupo.text()).toBeTruthy();
      const emailLeitor = `leitor.${Date.now()}.${test.info().project.name}@nitrous.test`;
      const func = await page.request.post("/v1/funcionarios", { headers, data: { nome: "Leitor EST03", email: emailLeitor, lojas: [lojaAtual], acesso: { permitir: true, grupo_id: (await grupo.json()).id, senha: SENHA } } });
      expect(func.ok(), await func.text()).toBeTruthy();
      const leitor = await browser.newPage();
      try {
        await leitor.route("**/v1/relatorios/integridade-estoque*", async (route) => {
          const real = await route.fetch();
          const corpo = await real.json();
          const b = corpo.blocos[0];
          b.linhas = [b.colunas.map((c: { id: string }) => ({ item_id: arroz.id, loja_id: lojaAtual, ajuste: "-94.000", produto: "Arroz stub atual" })[c.id] ?? "")];
          corpo.total = 1;
          await route.fulfill({ response: real, json: corpo });
        });
        await entrar(leitor, emailLeitor, { aguardarSaida: true });
        await leitor.goto("/relatorios/estoque/integridade-estoque");
        await expect(leitor.getByTestId("rel-tabela")).toContainText("Sem permissão");
        await expect(leitor.getByTestId("gerar-ajuste")).toHaveCount(0);
      } finally {
        await leitor.close();
      }
    }

    // O formulário de ajuste abre preenchido pelo endereço (é o que o botão usa)
    await page.goto(`/estoque/ajustes/novo?item=${arroz.id}&tipo=saida&qtd=2&obs=${encodeURIComponent("Correção de integridade: teste")}`);
    await expect(page.getByLabel("Observações")).toHaveValue("Correção de integridade: teste");
    await expect(page.getByText("Arroz EST03")).toBeVisible();

    // Sem estouro horizontal em nenhuma largura, nos dois temas
    await page.goto("/relatorios/estoque/integridade-estoque");
    await semEstouroEmTodas(page, { larguras: LARGURAS_COMPLETAS });
  } finally {
    await page.close();
  }
});
