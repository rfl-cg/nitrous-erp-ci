import { expect, test, type Page } from "@playwright/test";
import { CONSOLE, conferirLayout, criarDono, entrarNoConsole } from "./helpers/console";
import { aplicarTema, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// M71: menu do console por assunto. Cada grupo com as telas na ordem, todo endereço antigo (#id) continua abrindo a sua tela e nenhum
// código interno de planejamento aparece. Roda no computador e em todos os perfis de toque.
const MENU: [grupo: string, telas: [id: string, menu: string, titulo?: string][]][] = [
  ["Início", [["visao", "Visão geral"]]],
  ["Desenvolvimento", [["lotes", "Lotes e publicações"], ["github", "GitHub"], ["issues", "Issues do GitHub"], ["atualizacoes", "Atualizações"], ["ideias", "Ideias e novas funções"], ["melhorias", "Melhorias"], ["recursos", "Recursos em teste"]]],
  ["Servidor", [["vps", "VPS e serviços"], ["erros", "Erros e desempenho"], ["logs", "Central de registros"], ["banco", "Banco e backups"], ["filas", "Filas e tarefas"], ["integracoes", "Integrações"], ["status", "Página de status"]]],
  ["Financeiro", [["planos", "Planos"], ["cupons", "Cupons"], ["custos", "Custos e margem"]]],
  ["Comunicação", [["whatsapp", "WhatsApp"], ["resumo", "Alertas e resumo diário", "Resumo e alertas"]]],
  ["Clientes", [["empresas", "Empresas"], ["suporte", "Suporte e avisos"], ["uso", "Uso do produto"], ["funil", "Funil de cadastro"], ["fiscal", "Fiscal"]]],
  ["IA e segurança", [["ia", "IA e mensagens"], ["seguranca", "Segurança"], ["lgpd", "LGPD e dados"], ["passkeys", "Passkeys"], ["auditoria", "Registro de auditoria"]]],
];
// Telas que pertencem a outros pacotes do lote 71 (ALERTAS, CD-41 e CD-36): cada um tira o código do próprio cabeçalho e a linha daqui.
const CODIGO_DE_OUTRO_PACOTE = ["resumo", "ia", "whatsapp"];

/** Foto da tela; o espelho de testes guarda a pasta `test-results/telas`. */
const fotografar = (page: Page, nomeDoPerfil: string, nome: string) => page.screenshot({ path: `test-results/telas/m71-${nomeDoPerfil}-${nome}.png`, animations: "disabled" });
const menu = (page: Page) => page.getByRole("navigation", { name: "Seções do console" });
const botaoMenu = (page: Page) => page.getByRole("button", { name: "Abrir menu" });

/** Texto a 200%: o tamanho calculado de cada elemento, dobrado (o console mede em px, o tamanho da raiz não o alcança). */
const dobrarTexto = (page: Page) =>
  page.evaluate(() => {
    const els = [...document.querySelectorAll<HTMLElement>("body *")];
    const tamanhos = els.map((e) => parseFloat(getComputedStyle(e).fontSize));
    els.forEach((e, i) => (e.style.fontSize = `${tamanhos[i] * 2}px`));
  });

/** Elementos da barra do topo cortados ou fora dela. */
const cortadosNoTopo = (page: Page) =>
  page.evaluate(() => {
    const topo = document.querySelector(".top")!.getBoundingClientRect();
    return [...document.querySelectorAll<HTMLElement>(".top .brand, .top .brand span, .top .icon-btn, .top .avatar, .top .env")]
      .filter((e) => e.getClientRects().length > 0)
      .filter((e) => {
        const r = e.getBoundingClientRect();
        const sobra = !e.matches(".icon-btn") && e.clientWidth > 0 && (e.scrollWidth > e.clientWidth + 1 || (e.matches(".mark, .avatar") && e.scrollHeight > e.clientHeight + 1));
        return sobra || r.top < topo.top - 1 || r.bottom > topo.bottom + 1 || r.right > document.documentElement.clientWidth + 1;
      })
      .map((e) => `${e.className || e.tagName} «${e.textContent?.trim()}»`);
  });

test("o menu agrupa as telas por assunto, mantém os endereços e cabe com o texto ampliado", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  // no computador, as fotos e as medidas são a 1366 px
  if (!perfil(info).toque) await page.setViewportSize({ width: 1366, height: 768 });

  const gaveta = await botaoMenu(page).isVisible();
  if (gaveta) await botaoMenu(page).click();
  await expect(menu(page).getByRole("heading", { level: 2 })).toHaveText(MENU.map(([g]) => g));
  for (const [grupo, telas] of MENU) {
    // «Visão geral» pode trazer o número de alertas ao lado
    await expect(menu(page).getByRole("group", { name: grupo, exact: true }).getByRole("link")).toHaveText(telas.map(([, nome]) => new RegExp(`^${nome}\\d*$`)));
  }
  await conferirLayout(page, info, "menu");
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await fotografar(page, info.project.name, `menu-${tema}`);
  }
  await aplicarTema(page, "light");
  if (gaveta) {
    await page.keyboard.press("Escape");
    await expect(botaoMenu(page)).toHaveAttribute("aria-expanded", "false");
  }

  for (const [, telas] of MENU) {
    for (const [id, nome, titulo] of telas) {
      await page.evaluate((h) => { location.hash = h; }, id);
      await expect(page.getByRole("heading", { level: 1, name: titulo ?? nome, exact: true }), `#${id}`).toBeVisible();
      await expect(page).toHaveTitle(`${nome} · Nitrous Plataforma`);
      if (!CODIGO_DE_OUTRO_PACOTE.includes(id)) await expect.soft(page.locator("body"), `#${id}`).not.toContainText(/\b(CD|WA|EMP|MEL)-\d+/);
    }
  }

  // endereço direto da última tela: o item atual já está à vista no menu
  await page.goto(CONSOLE + "/#auditoria");
  await expect(page.getByRole("heading", { level: 1, name: "Registro de auditoria" })).toBeVisible();
  if (gaveta) await botaoMenu(page).click();
  await expect(menu(page).getByRole("link", { name: "Registro de auditoria" })).toBeInViewport({ ratio: 1 });
  await expect(menu(page).getByRole("link", { name: "Registro de auditoria" })).toHaveAttribute("aria-current", "page");
  if (gaveta) await page.keyboard.press("Escape");

  // texto a 200%: a barra do topo cresce sem cortar nada e o menu continua abaixo dela, sem rolagem lateral
  await page.evaluate(() => { location.hash = "passkeys"; });
  await expect(page.getByRole("heading", { level: 1, name: "Passkeys" })).toBeVisible();
  await dobrarTexto(page);
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await expect.poll(() => cortadosNoTopo(page), { message: `barra do topo a 200% (${tema})` }).toEqual([]);
    await semRolagemLateral(page, { mensagem: `texto a 200% (${tema})`, tolerancia: 1 });
    await fotografar(page, info.project.name, `topo-200-${tema}`);
    if (gaveta) await botaoMenu(page).click();
    await expect
      .poll(() => page.evaluate(() => Math.round(document.querySelector(".nav")!.getBoundingClientRect().top - document.querySelector(".top")!.getBoundingClientRect().bottom)), { message: "o menu começa abaixo da barra" })
      .toBe(0);
    await expect.poll(() => page.evaluate(() => [...document.querySelectorAll<HTMLElement>(".nav a, .nav h2")].filter((e) => e.scrollWidth > e.clientWidth + 1).map((e) => e.textContent)), { message: "rótulos do menu a 200%" }).toEqual([]);
    // só os visíveis: sem gaveta (1024 px ou mais), o botão «Abrir menu» fica oculto
    const alvos = await page.locator(".top .icon-btn:visible, .nav a:visible").evaluateAll((es) => es.map((e) => e.getBoundingClientRect().height));
    if (await page.evaluate(() => matchMedia("(pointer: coarse), (max-width: 899px)").matches)) expect(Math.min(...alvos)).toBeGreaterThanOrEqual(43.99);
    await fotografar(page, info.project.name, `menu-200-${tema}`);
    if (gaveta) await page.keyboard.press("Escape");
  }
});
