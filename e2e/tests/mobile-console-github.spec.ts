import { expect, test, type Page } from "@playwright/test";
import { conferirLayout, criarDono, entrarNoConsole, irPara } from "./helpers/console";
import { TEMPO } from "./helpers/tempos";

// Tela «GitHub» do console do dono. O primeiro estado é o do servidor de teste, sem token (nada sai para o GitHub); os de dados
// são respostas simuladas em /v1/plataforma/github. Datas fixas e nomes fictícios.
const ROTA = /\/v1\/plataforma\/github(\?|$)/;
const EM = "2026-01-10T15:00:00Z";
const LONGO = "Corrige o recebimento de mercadoria quando a mesma nota chega duas vezes pelo leitor de código de barras em dois aparelhos diferentes";
const ok = { configurado: true, disponivel: true, atualizado_em: EM, falta: [] as string[] };

function painel() {
  return {
    repositorio: "exemplo/repo",
    link: "https://github.com/exemplo/repo",
    commits: { ...ok, itens: [{ titulo: LONGO, em: EM, link: "https://github.com/exemplo/repo/commit/1" }] },
    pull_requests: { ...ok, mais: false, itens: [{ numero: 7, titulo: "Junta o pacote de estoque", ramo: "pacote/estoque-com-um-nome-muito-comprido-sem-espacos-para-quebrar-a-linha", rascunho: true, atualizado_em: EM }] },
    ramos: { ...ok, mais: true, itens: [{ nome: "integracao/lote", link: "https://github.com/exemplo/repo/tree/integracao/lote" }] },
    issues: { ...ok, total: 9, link: "https://github.com/exemplo/repo/issues" },
    testes: ok,
    repositorios_de_teste: [
      {
        ...ok, repositorio: "exemplo/testes", link: "https://github.com/exemplo/testes/actions", vagas_em_uso: 14, vagas: 20, rodadas_em_andamento: 1,
        rodadas: [
          { id: 2, nome: "Conferência de recebimento", fluxo: "E2E em foco", ramo: "foco", estado: "com_falha", partes_total: 8, partes_aprovadas: 7, falhas: ["celular"], iniciada_em: "2026-01-10T11:00:00Z", duracao_segundos: 1080, pode_repetir: true, link: "https://github.com/exemplo/testes/actions/runs/2" },
          { id: 3, nome: "Lote completo", fluxo: "E2E em partes", ramo: "lote", estado: "em_andamento", partes_total: 25, partes_aprovadas: 17, falhas: [], iniciada_em: "2026-01-10T10:00:00Z", duracao_segundos: 2460, pode_repetir: false },
        ],
      },
      { ...ok, disponivel: false, repositorio: "exemplo/apoio", link: "https://github.com/exemplo/apoio/actions", vagas_em_uso: 4, vagas: 20, rodadas_em_andamento: 0, rodadas: [] },
    ],
    rodadas_completas: [{ repositorio: "exemplo/testes", nome: "Lote anterior", em: EM, duracao_segundos: 3960, aprovada: true, partes_total: 25, partes_aprovadas: 25 }],
    copia: { configurado: true, disponivel: true, falta: [] as string[], arquivo: "nitrous-github-2026-01-10.tar.gpg", em: EM, atrasada: false },
  };
}

async function abrir(page: Page) {
  await irPara(page, /^GitHub$/);
  await expect(page.getByRole("heading", { level: 1, name: "GitHub", exact: true })).toBeVisible();
}

test("GitHub no console: sem configuração, com dados e repetição do que falhou", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  const tela = page.locator(".scr.gh");

  await abrir(page);
  await expect(tela.getByText("Testes: não configurado")).toBeVisible();
  await expect(tela.getByText(/NITROUS_GITHUB_READ_TOKEN/).first()).toBeVisible();
  await conferirLayout(page, info, "GitHub sem configuração");

  let pedido: unknown;
  await page.route(ROTA, (r) => r.fulfill({ json: painel() }));
  await page.route(/\/v1\/plataforma\/github\/rodadas\//, (r) => {
    pedido = [r.request().method(), new URL(r.request().url()).pathname, r.request().postDataJSON()];
    return r.fulfill({ status: 204 });
  });
  await irPara(page, /^Empresas$/); // «Visão geral» leva o contador de alertas no nome
  await abrir(page);
  for (const texto of ["18 de 40 vagas em uso", "25/25", "Em dia", "14 de 20", LONGO]) await expect(tela.getByText(texto, { exact: false }).first()).toBeVisible();
  await expect(tela.getByText("Sem resposta do GitHub").first()).toBeVisible();
  // a em andamento vem primeiro, mesmo sendo mais antiga
  await expect(tela.locator("tbody tr").first()).toContainText("Lote completo");
  await expect(tela.locator("tbody tr").first().getByRole("button")).toHaveCount(0);
  await conferirLayout(page, info, "GitHub com dados");

  const repetir = tela.getByRole("button", { name: "Repetir falha da rodada Conferência de recebimento" });
  await repetir.click();
  const janela = page.getByRole("dialog", { name: "Repetir partes com falha" });
  await janela.getByRole("button", { name: "Repetir falha" }).click();
  await expect(janela.getByText("Informe o motivo, com pelo menos 10 caracteres.")).toBeVisible();
  expect(pedido).toBeUndefined();
  await janela.getByLabel(/Motivo/).fill("Falha de rede no executor");
  await janela.getByRole("button", { name: "Repetir falha" }).click();
  await expect(page.getByText("Repetição solicitada ao GitHub.")).toBeVisible();
  expect(pedido).toEqual(["POST", "/v1/plataforma/github/rodadas/exemplo/testes/2/repetir", { motivo: "Falha de rede no executor" }]);
});
