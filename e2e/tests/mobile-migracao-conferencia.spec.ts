import { fecharFolha } from "./helpers/esperas";
import { expect, test, type Route } from "@playwright/test";
import { MEIO_DIA_FISCAL } from "./datas";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { verificaLayout } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// MIG-02: «Conferir a migração» na aba «Conectar pela API». A pilha de E2E aponta o GestãoClick para uma porta fechada, então
// as respostas da conferência vêm de rotas simuladas do navegador (a integração com o GestãoClick falso é coberta pelos testes
// Go de migracao_conferencia_test.go). O que se prova aqui é a tela: tabela, divergências, relatórios, reprocessar e o layout
// em todos os perfis (desktop e toque).
const semAlvoDeToque = { navegacao: ".nao-existe-no-desktop" };

const agora = MEIO_DIA_FISCAL; // data fixa: o teste não depende do dia de hoje
const EXEC = "0198a000-0000-7000-8000-000000000001";
const C_DIF = "0198a000-0000-7000-8000-0000000000c1";
const C_OK = "0198a000-0000-7000-8000-0000000000c2";

const linha = (o: Record<string, unknown>) => ({ tipo: "contagem", erros: 0, ignorados: 0, observacao: "", divergencias: [], ...o });
const conferenciaComDiferenca = {
  id: C_DIF, execucao_id: EXEC, versao: 1, automatica: true, estado: "diferenca", diferencas: 2, tem_relatorio: true, criado_por_nome: "Automática (fim da execução)", criado_em: agora,
  linhas: [
    linha({
      recurso: "clientes", titulo: "Clientes", origem: "120", destino: "108", diferenca: "12", estado: "diferenca", erros: 12,
      divergencias: [
        { externo_id: "101", ref: "Me*** Bo*** Pr***", motivo: "Erro na migração: CPF/CNPJ inválido.", obsoleto: false },
        { externo_id: "102", ref: "An*** Ri***", motivo: "O registro do Nitrous não existe mais (apagado depois de migrar).", obsoleto: true },
      ],
    }),
    linha({ recurso: "produtos", titulo: "Produtos", origem: "40", destino: "40", diferenca: "0", estado: "ok" }),
    linha({ tipo: "valor", recurso: "estoque_qtd:10", titulo: "Estoque de Luxus: quantidade", origem: "310", destino: "298", diferenca: "12", estado: "diferenca" }),
    linha({ tipo: "valor", recurso: "contas_receber_aberto_valor", titulo: "Contas a receber em aberto: valor", origem: "1500.00", destino: "1500.00", diferenca: "0.00", estado: "ok" }),
  ],
};
const conferenciaOk = {
  ...conferenciaComDiferenca, id: C_OK, automatica: false, estado: "ok", diferencas: 0, criado_por_nome: "Admin MIG02",
  linhas: [linha({ recurso: "clientes", titulo: "Clientes", origem: "120", destino: "120", diferenca: "0", estado: "ok" })],
};
const resumo = (c: typeof conferenciaOk) => ({ ...c, linhas: [] });

test("confere a migração: tabela, divergências, relatórios e reprocessar só os com diferença", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxo);
  const toque = !!testInfo.project.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  await cadastrarEmpresa(page, "Empresa MIG02", emailUnico("mig02", testInfo), { nome: "Admin MIG02" });

  let atual = conferenciaComDiferenca;
  const chamadas = { reprocessar: 0, conferir: 0 };
  const json = (route: Route, corpo: unknown, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(corpo) });
  await page.route("**/migracao-gestaoclick/api/**", async (route) => {
    const { pathname } = new URL(route.request().url());
    const caminho = pathname.slice(pathname.indexOf("/migracao-gestaoclick/api") + "/migracao-gestaoclick/api".length);
    const metodo = route.request().method();
    if (caminho === "/conexao") return json(route, { configurada: true, final_access: "AbCd", testado_em: agora, teste_ok: true, teste_mensagem: "Conectado: 1 loja(s) no GestãoClick.", lojas_gc: [{ id: "10", nome: "Luxus" }], mapa_lojas: {}, atualizado_em: agora });
    if (caminho === "/recursos") return json(route, [{ chave: "clientes", titulo: "Clientes", grupo: "cadastros", por_loja: false, depende: [], descricao: "CPF/CNPJ, contatos e endereço." }]);
    if (caminho === "/execucoes") {
      return json(route, [{
        id: EXEC, status: "concluida", recursos: ["clientes"], mapa_lojas: {}, opcoes: {}, mensagem: "Migração concluída.", cancelando: false, qtd_erros: 12, erros: [], criado_por_nome: "Admin MIG02", criado_em: agora, atualizado_em: agora, concluido_em: agora,
        progresso: [{ recurso: "clientes", titulo: "Clientes", status: "concluido", total: 120, lidos: 120, criados: 108, atualizados: 0, ignorados: 0, erros: 12 }],
      }]);
    }
    if (caminho === "/conferencias" && metodo === "GET") {
      const itens = [resumo(atual)];
      return json(route, { items: itens, total: itens.length, page: 1, per_page: 8 });
    }
    if (caminho === "/conferencias" && metodo === "POST") {
      chamadas.conferir++;
      atual = conferenciaOk;
      return json(route, conferenciaOk);
    }
    if (caminho === `/conferencias/${C_DIF}`) return json(route, conferenciaComDiferenca);
    if (caminho === `/conferencias/${C_OK}`) return json(route, conferenciaOk);
    if (caminho.endsWith("/relatorio")) {
      const csv = new URL(route.request().url()).searchParams.get("formato") === "csv";
      return route.fulfill({
        status: 200, contentType: csv ? "text/csv; charset=utf-8" : "application/pdf",
        headers: { "Content-Disposition": `attachment; filename="conferencia.${csv ? "csv" : "pdf"}"` }, body: csv ? "Conferência;Estado\nClientes;Diferença\n" : "%PDF-1.4\n%%EOF",
      });
    }
    if (caminho.endsWith("/reprocessar")) {
      chamadas.reprocessar++;
      atual = conferenciaOk;
      return json(route, { id: EXEC, status: "pendente", recursos: ["clientes"], mapa_lojas: {}, opcoes: {}, progresso: [], mensagem: "", cancelando: false, qtd_erros: 0, erros: [], criado_por_nome: "Admin MIG02", criado_em: agora, atualizado_em: agora, concluido_em: null }, 202);
    }
    return route.fallback();
  });

  await page.goto("/configuracoes/migracao-gestaoclick?aba=api");
  const secao = page.getByTestId("gc-conferencia");
  await expect(secao.getByRole("heading", { name: "Conferir a migração" })).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId("gc-conferencia-estado")).toContainText("2 recursos com divergência");

  // totais por recurso e valores, com a diferença e o estado de cada linha (no celular a tabela vira cartões)
  const detalhe = page.getByTestId("gc-conferencia-detalhe");
  await expect(detalhe.getByText("Totais por recurso")).toBeVisible();
  const totais = detalhe.getByTestId("gc-conferencia-tabela").first();
  await expect(totais.getByText(/^(?:Conferência\s*)?Clientes$/)).toBeVisible();
  await expect(detalhe.getByText("Estoque de Luxus: quantidade")).toBeVisible();
  await expect(totais.getByText(/^(?:No GestãoClick\s*)?120$/)).toBeVisible();
  await expect(detalhe.getByText("Diferença", { exact: true }).first()).toBeVisible();

  // o que não veio e por quê: nome mascarado, nunca documento
  const div = page.getByTestId("gc-divergencias");
  await expect(div.getByText("Me*** Bo*** Pr***")).toBeVisible();
  await expect(div.getByText("Erro na migração: CPF/CNPJ inválido.")).toBeVisible();
  await expect(div.getByText("não existe mais")).toBeVisible();
  await verificaLayout(page, toque ? { formularios: true } : semAlvoDeToque);

  // relatórios: PDF e CSV baixam
  for (const [teste, ext] of [["gc-conferencia-pdf", "pdf"], ["gc-conferencia-csv", "csv"]] as const) {
    const download = page.waitForEvent("download");
    await page.getByTestId(teste).click();
    if (toque && ext === "pdf") {
      const folha = page.getByRole("dialog", { name: "Imprimir e compartilhar" });
      await folha.getByRole("button", { name: "Baixar arquivo" }).click();
      await fecharFolha(page, () => folha.getByRole("button", { name: "Fechar", exact: true }).last().click());
    }
    const baixado = await download;
    expect(baixado.suggestedFilename()).toBe(`conferencia.${ext}`);
  }

  // reprocessar só estes: pede confirmação e chama a API uma vez
  await page.getByTestId("gc-reprocessar").click();
  await page.getByRole("button", { name: "Reprocessar", exact: true }).click();
  await expect.poll(() => chamadas.reprocessar).toBe(1);

  // depois do reprocessamento a conferência seguinte fecha
  await page.getByTestId("gc-conferir").click();
  await expect.poll(() => chamadas.conferir).toBe(1);
  await expect(page.getByTestId("gc-conferencia-estado")).toContainText("Todos os recursos conferem");
  await expect(page.getByTestId("gc-reprocessar")).toHaveCount(0);
  await verificaLayout(page, toque ? { formularios: true } : semAlvoDeToque);
  await context.close();
});
