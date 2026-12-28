import { conferirAlturaDeToque } from "./helpers/layout";
// TD-ERRO-LISTAS-a: as listas do financeiro (Boletos e Cheques) com a API em 500 mostram «Não foi possível carregar» e
// «Tentar de novo», nunca o vazio («Nenhum boleto emitido», «Nenhum cheque recebido»); tentar de novo recarrega e, sem dado,
// cai no vazio de verdade. Sem rede, o motivo é o texto curto de conexão. No detalhe (lançamento e extrato), 404 continua
// «… não encontrado» com «Voltar» e só os outros erros viram «Tentar de novo». Computador e os perfis de toque.
import { expect, test } from "@playwright/test";
import { cadastrarEmpresa } from "./helpers/empresa";
import { conferirErroDeLista, conferirErroSemRede, type CasoDeErro } from "./helpers/erro-lista";
import { falharLista } from "./helpers/falhar-rota";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// o vazio que nunca pode aparecer é o texto do «Nenhum…»; o estado de verdade, depois do «Tentar de novo», é o `data-testid` dele
const CASOS: CasoDeErro[] = [
  { nome: "boletos", url: "/financeiro/boletos", api: /\/v1\/financeiro\/boletos(\?|$)/, depois: (p) => p.getByTestId("boletos-vazio"), ausente: (p) => p.getByText("Nenhum boleto emitido") },
  { nome: "cheques", url: "/financeiro/cheques", api: /\/v1\/financeiro\/cheques(\?|$)/, depois: (p) => p.getByTestId("cheques-vazio"), ausente: (p) => p.getByText("Nenhum cheque recebido") },
];

test("financeiro: lista que falha mostra o erro com «Tentar de novo», não o «Nenhum…»", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque } = perfil(info);
  await cadastrarEmpresa(page, "Erro Fin", `tderro.${info.project.name}.${Date.now()}@nitrous.test`);

  for (const c of CASOS) {
    await test.step(`${c.nome}: 500`, () => conferirErroDeLista(page, c, { toque }));
    await test.step(`${c.nome}: sem rede`, () => conferirErroSemRede(page, c));
  }
});

const DETALHES = [
  { nome: "lançamento", url: "/financeiro/contas-a-receber", api: /\/v1\/financeiro\/contas-a-receber\/[0-9a-f-]{36}(\?|$)/, titulo: "Lançamento não encontrado" },
  { nome: "extrato", url: "/financeiro/conciliacao", api: /\/v1\/financeiro\/extratos\/[0-9a-f-]{36}\/linhas(\?|$)/, titulo: "Extrato não encontrado" },
];

test("financeiro: detalhe que não existe (404) mostra «não encontrado» com «Voltar»; outro erro, «Tentar de novo»", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque } = perfil(info);
  await cadastrarEmpresa(page, "Erro Fin 404", `tderro404.${info.project.name}.${Date.now()}@nitrous.test`);

  for (const d of DETALHES) {
    await test.step(`${d.nome}: 404 da API`, async () => {
      await page.goto(`${d.url}/${crypto.randomUUID()}`);
      await expect(page.getByText(d.titulo)).toBeVisible();
      await expect(page.getByText("Não foi possível carregar")).toHaveCount(0);
      const voltar = page.getByRole("link", { name: "Voltar" });
      await expect(voltar).toBeVisible();
      if (toque) conferirAlturaDeToque((await voltar.boundingBox())?.height ?? 0);
      await voltar.click();
      await expect(page).toHaveURL(new RegExp(`${d.url}(\\?|$)`));
    });

    await test.step(`${d.nome}: 500 e depois 404`, async () => {
      // a 1ª chamada falha com 500 (erro com «Tentar de novo»); a seguinte chega à API, que responde 404 (não encontrado)
      // roteiro:erro-lista:ok detalhe: 500 e depois 404 «não encontrado» é outro passo (não cai no estado de uma lista)
      const f = await falharLista(page, d.api, 1);
      await page.goto(`${d.url}/${crypto.randomUUID()}`);
      const erro = page.getByRole("alert").filter({ hasText: "Não foi possível carregar" });
      await expect(erro).toBeVisible();
      await expect(page.getByText(d.titulo)).toHaveCount(0);
      await erro.getByRole("button", { name: "Tentar novamente" }).click();
      await expect(page.getByText(d.titulo)).toBeVisible();
      await expect(erro).toHaveCount(0);
      expect(f.falhas()).toBe(1);
      await f.parar();
    });
  }
});
