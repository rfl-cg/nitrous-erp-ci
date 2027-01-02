import { mkdirSync } from "node:fs";
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { conferirLayout, criarDono, entrarNoConsole, irPara } from "./helpers/console";
import { aplicarTema, capturaInteira, semRolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// CD-39: implantação das empresas no console. A lista e o contato são de verdade; os dados extremos são simulados no navegador.

const LISTA = /\/v1\/plataforma\/clientes\/implantacao\?/;
const LONGO = "Comércio de Materiais de Construção e Acabamentos Irmãos Albuquerque de Teste Ltda";

async function abrirTela(page: Page, request: Parameters<typeof criarDono>[1], info: TestInfo) {
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /^Implantação das empresas$/);
  await expect(page.getByRole("heading", { level: 1, name: "Implantação das empresas" })).toBeVisible();
}

// a tabela cabe no cartão: nenhuma coluna nem botão fica escondido à direita
const semColunaCortada = async (page: Page) => expect(await page.locator(".tw").evaluate((e) => e.scrollWidth - e.clientWidth), "coluna cortada").toBeLessThanOrEqual(1);

// imagens para conferência (o espelho guarda test-results/telas), claro e escuro
async function fotos(page: Page, nome: string) {
  mkdirSync("test-results/telas", { recursive: true });
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await page.evaluate(() => Promise.all(document.getAnimations().filter((a) => a instanceof CSSTransition).map((a) => a.finished.catch(() => undefined))));
    await capturaInteira(page, `test-results/telas/cd39-${page.viewportSize()!.width}-${nome}-${tema}.png`);
  }
  await aplicarTema(page, "light");
}

test("mostra o passo em que a empresa parou, registra o contato e guarda o filtro no endereço", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await abrirTela(page, request, info);
  // a empresa do próprio dono, cadastrada neste perfil, ainda tem passos pendentes
  const prefixo = `Dono ${info.project.name} `;
  await page.getByRole("searchbox", { name: "Buscar empresa" }).fill(prefixo);
  await expect(page).toHaveURL(/#implantacao\?q=/);
  const botao = page.getByRole("button", { name: new RegExp(`^Registrar contato com ${prefixo}`) }).first();
  const linha = page.getByRole("row").filter({ has: botao });
  await expect(linha).toContainText(/\d de \d/);
  await botao.click();
  const m = page.getByRole("dialog", { name: "Registrar contato" });
  await m.getByLabel("Resumo do contato").fill(`Ajuda na implantação ${info.project.name} ${Date.now().toString(36)}`);
  await m.getByRole("button", { name: "Salvar contato" }).click();
  await expect(page.getByText("Contato registrado", { exact: true })).toBeVisible();
  await expect(m).toBeHidden();
  await expect(linha.locator('td[data-l="Último contato"]')).not.toHaveText("Nenhum");
  await page.reload();
  await expect(page.getByRole("searchbox", { name: "Buscar empresa" })).toHaveValue(prefixo);

  // o atalho da tela de saúde abre só a empresa escolhida
  await irPara(page, /^Saúde dos clientes$/);
  await page.getByRole("button", { name: /^Todas/ }).click();
  await page.getByRole("searchbox", { name: "Buscar empresa" }).fill(prefixo);
  await page.getByRole("link", { name: new RegExp(`^Ver a implantação de ${prefixo}`) }).first().click();
  await expect(page).toHaveURL(/#implantacao\?empresa=/);
  await expect(page.getByRole("heading", { name: "Implantação da empresa" })).toBeVisible();
  await page.getByRole("button", { name: "Ver todas as empresas" }).click();
  await expect(page.getByRole("searchbox", { name: "Buscar empresa" })).toBeVisible();
});

test("nome longo, passos pendentes e busca sem resultado cabem na tela", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const passos = ["Dados da empresa", "Certificado digital", "Produtos cadastrados", "Formas de pagamento", "Plano de contas", "Primeiro cliente", "Primeira venda", "Equipe"]
    .map((titulo, i) => ({ id: `p${i}`, titulo, feito: false }));
  const empresa = (n: number, nome: string, extra: Record<string, unknown>) => ({
    empresa_id: `0f8fad5b-d9cb-469f-a165-70867728950${n}`, empresa: nome, situacao: "teste", criada_em: "2025-01-10T12:00:00Z", feitos: 0, total: 8, parou_em: "Dados da empresa", parou_em_id: "p0", passos, ...extra,
  });
  await page.route(LISTA, (rota) => {
    const vazia = new URL(rota.request().url()).searchParams.get("q") === "zzz";
    return rota.fulfill({
      json: {
        items: vazia ? [] : [empresa(1, LONGO, {}), empresa(2, "semespacoalgumnonomedaempresadetestemuitocomprida", { situacao: "ativa", feitos: 8, parou_em: "", parou_em_id: "", passos: passos.map((p) => ({ ...p, feito: true })), ultimo_contato_em: "2026-12-01T12:00:00Z" })],
        total: vazia ? 0 : 60, page: 1, per_page: 25, pendentes: 59, concluidas: 1, paradas: [{ id: "p0", titulo: "Dados da empresa", empresas: 59 }],
      },
    });
  });
  await abrirTela(page, request, info);
  await expect(page.getByText(LONGO)).toBeVisible();
  await expect(page.getByText("Página 1 de 3")).toBeVisible();
  await semColunaCortada(page);
  await conferirLayout(page, info, "implantacao");
  await semRolagemLateral(page, { mensagem: "implantação com dados extremos", tolerancia: 1 });
  await fotos(page, "lista");
  // larguras de computador pedidas pelo projeto; os perfis de toque já usam a própria largura
  if (!info.project.use.hasTouch) {
    const janela = page.viewportSize()!;
    for (const width of [1920, 1366]) {
      await page.setViewportSize({ width, height: janela.height });
      await semRolagemLateral(page, { mensagem: `implantação em ${width}px`, tolerancia: 1 });
      await semColunaCortada(page);
      await fotos(page, "lista-pc");
    }
    await page.setViewportSize(janela);
  }
  await page.getByRole("searchbox", { name: "Buscar empresa" }).fill("zzz");
  await expect(page.getByText("Nenhuma empresa encontrada")).toBeVisible();
  await page.getByRole("button", { name: "Limpar filtros" }).click();
  await expect(page.getByText(LONGO)).toBeVisible();
});
