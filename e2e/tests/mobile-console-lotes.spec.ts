import { expect, test } from "@playwright/test";
import { conferirLayout, criarDono, entrarNoConsole, irPara } from "./helpers/console";
import { TEMPO } from "./helpers/tempos";

// CD-23: «Lotes e publicações». Sem configuração no servidor de teste, o quadro diz o que falta; os demais estados vêm de respostas
// preparadas (o GitHub é coberto pelos testes Go). Datas fixas: nada depende do dia de hoje.
const TITULO = "Lotes e publicações";
const LONGO = "Conciliação-bancária-com-um-título-sem-espaço-que-precisa-quebrar-em-qualquer-ponto-para-não-alargar-a-tela";

const lote = (numero: number, estado: string, extra: object = {}) => ({ numero, titulo: `Lote de exemplo ${numero}`, estado, pacotes_prontos: 1, pacotes_total: 4, ...extra });
const quadro = {
  configurado: true,
  falta: [],
  disponivel: true,
  lido_em: "2030-03-10T15:00:00Z",
  placar: {
    atualizado_em: "2030-03-10T15:00:00Z",
    previsao: "2031-01-01",
    lotes: [
      lote(70, "em_teste", { titulo: LONGO, previsao: "2031-01-01", falta: "Testes das telas" }),
      lote(71, "planejado", { pacotes_prontos: 0, pacotes_total: 1 }),
      ...[64, 65, 66, 67, 68, 69].map((n) => lote(n, "publicado", { pacotes_prontos: 4 })),
    ],
  },
};
const publicacoes = {
  total: 11,
  pagina: 1,
  por_pagina: 10,
  itens: [
    { versao: "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678", titulo: "Corrige a soma do carrinho", link: "https://github.com/exemplo/repo/commit/a1b2c3d4", migration: "2640_publicacoes", ambiente: "prod", primeira_subida: "2030-12-31T23:30:00Z", no_ar: true },
    { versao: "f".repeat(40), migration: "2450_movimentos_estoque_loja_data_com_um_nome_bem_longo", ambiente: "staging", primeira_subida: "2030-12-30T12:00:00Z", no_ar: false },
  ],
};

test("lotes e publicações: sem configuração, quadro completo, leitura antiga e falha", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);

  // sem interceptar: o servidor de teste não tem token nem arquivo do quadro
  await irPara(page, /^Lotes e publicações$/);
  await expect(page.getByRole("heading", { level: 1, name: TITULO, exact: true })).toBeVisible();
  await expect(page.getByText("Quadro de lotes não configurado")).toBeVisible();
  await expect(page.getByText(/NITROUS_GITHUB_READ_TOKEN e NITROUS_GITHUB_PLACAR/)).toBeVisible();
  await expect(page.getByRole("heading", { name: /^Histórico de publicações/ })).toBeVisible();
  await conferirLayout(page, info, `${TITULO}: sem configuração`);

  let atual: object = quadro;
  await page.route("**/v1/plataforma/lotes", (r) => r.fulfill({ json: atual }));
  await page.route("**/v1/plataforma/publicacoes*", (r) => {
    const pagina = Number(new URL(r.request().url()).searchParams.get("pagina"));
    return r.fulfill({ json: pagina === 2 ? { ...publicacoes, pagina: 2, itens: [{ ...publicacoes.itens[1], versao: "e".repeat(40) }] } : publicacoes });
  });
  await irPara(page, /^Visão geral/);
  await irPara(page, /^Lotes e publicações$/);

  const etapas = page.getByRole("list", { name: "Etapas do lote 70" });
  await expect(etapas.getByRole("listitem")).toHaveCount(4);
  await expect(etapas.locator('[aria-current="step"]')).toContainText("Testes");
  await expect(page.getByText("Previsão geral: 01/01/2031")).toBeVisible();
  await expect(page.getByText("Pendências: Testes das telas")).toBeVisible();
  await expect(page.getByText("0 de 1 pacote concluído")).toBeVisible();
  // publicados: os cinco mais recentes, e o restante a pedido
  await expect(page.getByText("Lote 64 · Lote de exemplo 64")).toHaveCount(0);
  await page.getByRole("button", { name: "Exibir os 6 lotes publicados" }).click();
  await expect(page.getByText("Lote 64 · Lote de exemplo 64")).toBeVisible();

  await expect(page.getByRole("link", { name: "Corrige a soma do carrinho" })).toHaveAttribute("href", /github\.com\/exemplo\/repo/);
  await expect(page.getByText("Em produção")).toBeVisible();
  await expect(page.getByText("Ambiente: Homologação")).toBeVisible();
  await expect(page.getByText("ffffffff", { exact: true })).toBeVisible();
  await expect(page.getByText("Página 1 de 2 · 11 publicações")).toBeVisible();
  await conferirLayout(page, info, `${TITULO}: quadro`);
  await page.getByRole("button", { name: "Próxima" }).click();
  await expect(page.getByText("eeeeeeee", { exact: true })).toBeVisible();

  atual = { ...quadro, disponivel: false, problema: "O GitHub limitou o número de chamadas.", tentar_apos: "2030-03-10T18:00:00Z" };
  await irPara(page, /^Visão geral/);
  await irPara(page, /^Lotes e publicações$/);
  await expect(page.getByText(/O GitHub limitou o número de chamadas\. Nova tentativa a partir das 15:00\. O quadro abaixo é o da leitura de 10\/03\/2030/)).toBeVisible();
  await expect(etapas).toBeVisible();

  atual = { configurado: true, falta: [], disponivel: false, problema: "O arquivo do quadro de lotes não foi encontrado no repositório." };
  await irPara(page, /^Visão geral/);
  await irPara(page, /^Lotes e publicações$/);
  await expect(page.getByText("O arquivo do quadro de lotes não foi encontrado no repositório.")).toBeVisible();
  // o histórico continua listado quando o quadro falha
  await expect(page.getByRole("link", { name: "Corrige a soma do carrinho" })).toBeVisible();
  await conferirLayout(page, info, `${TITULO}: falha`);
});
