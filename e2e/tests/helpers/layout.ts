import { expect, type Locator, type Page, type TestInfo } from "@playwright/test";
import { perfil } from "./perfil";

/** Os dois temas do app (atributo `data-theme` do `<html>`). */
export const TEMAS = ["light", "dark"] as const;
export type Tema = (typeof TEMAS)[number];

/**
 * Troca o tema da página (`data-theme` do `<html>`), no ato e sem esperar nada. Único lugar dos E2E que escreve esse atributo (regra `tema` do corredor de roteiros);
 * o spec que testa o botão de tema clica nele e confere o atributo com `toHaveAttribute`, sem usar este atalho.
 * `tema` aceita `string` porque os laços `for (const tema of ["light", "dark"])` dos specs inferem `string`.
 */
export async function aplicarTema(page: Page, tema: Tema | (string & {})) {
  await page.evaluate((t) => { document.documentElement.dataset.theme = t; }, tema);
}

const CASAS_TOQUE = 2;
// evaluate roda no navegador, sem acesso ao helper. O ponto médio 43,995
// é representado logo abaixo dele em JS e ainda arredonda para 43,99.
export const LIMITE_INFERIOR_TOQUE = 44 - 0.5 * 10 ** -CASAS_TOQUE;

/** O Chromium pode devolver 43,99994 px para um alvo de 44 px após a rolagem. */
export function conferirAlturaDeToque(altura: number, mensagem?: string) {
  expect(Number(altura.toFixed(CASAS_TOQUE)), mensagem).toBeGreaterThanOrEqual(44);
}

export type OpcoesLayout = {
  /** Conteúdo visível que também deve caber na largura, além dos controles interativos. */
  conteudo?: string;
  /** Seletores cujos alvos de toque precisam ter pelo menos `minimo` px (padrão: cabeçalho e gaveta de navegação). */
  navegacao?: string;
  minimo?: number;
  /** Também mede campos de uma linha, botões de busca, botões da barra de salvar e interruptores (padrão: só a navegação). */
  formularios?: boolean;
};

/** Alvos dos formulários: campos de uma linha, botão de abrir a busca em folha, botões da barra de salvar e interruptores (M-17). */
const ALVOS_FORMULARIO = ".f :is(input, select):not([type=checkbox], [type=radio], [type=file]), .busca-abrir, .savebar .btn, .switch";

/**
 * Mede o layout da página atual e devolve os problemas achados (lista vazia = tudo certo):
 * - rolagem horizontal da página (`scrollWidth` maior que a largura do dispositivo, não a `innerWidth`, que o Chromium alarga no toque; o `overflow-x: clip` do desktop não conta);
 * - elemento interativo visível (ou conteúdo adicional solicitado) fora da tela (ignora o que está dentro de um contêiner que rola por conta própria, como `.table-wrap` e `.tabs`);
 * - elemento interativo cortado por um ancestral `hidden`/`clip` (sai da caixa dele: conteúdo que some sem rolagem);
 * - controle com a aparência nativa do navegador (borda `outset`/`inset`: a classe não tem estilo, ou a folha dela não foi carregada nesta tela);
 * - texto de botão, aba ou link-botão que sai da própria caixa (rótulo que não quebra linha e fica cortado);
 * - só no Modo vendedor (`.campo`): texto, controle ou cartão com borda dos lados colado na margem da coluna de conteúdo (tela sem `.cp-pg`);
 * - alvo de toque da navegação menor que 44 px.
 */
export async function medirLayout(page: Page, { navegacao = ".top, .gv", minimo = 44, formularios = false, conteudo = "" }: OpcoesLayout = {}): Promise<string[]> {
  // largura do DISPOSITIVO (a configurada no perfil), não `window.innerWidth`: nos perfis de toque (isMobile) o Chromium alarga a janela de layout quando o conteúdo estoura (360 → 362) e `scrollWidth <= innerWidth` passava mesmo com a página rolando para o lado
  const dispositivo = page.viewportSize()?.width ?? null;
  return page.evaluate(
    async ({ navegacao, minimo, limite, formularios, alvosForm, conteudo, dispositivo }) => {
      // mede só depois que as animações (ex.: a gaveta deslizando) terminarem
      // consulta o estado em vez de esperar `finished`: no celular, transições de cor já terminadas em botões fora da tela deixam a promessa pendente para sempre
      for (let i = 0; i < 100 && document.getAnimations().some((a) => a.playState === "running" || a.playState === "paused"); i++) await new Promise((r) => setTimeout(r, 50));
      const problemas: string[] = [];
      const largura = dispositivo ?? window.innerWidth;
      const nome = (el: Element) => {
        const t = (el.getAttribute("aria-label") || el.textContent || "").trim().replace(/\s+/g, " ").slice(0, 40);
        return `<${el.tagName.toLowerCase()}${el.className && typeof el.className === "string" ? "." + el.className.split(" ")[0] : ""}> "${t}"`;
      };

      // A-01: com «Tamanho da tela» ≠ 100% o scrollWidth do <body> vem em px do zoom (o do <html> e os retângulos, em px da tela): ×zoom para comparar com a janela
      const ancestralRola = (el: Element) => { for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) { const o = getComputedStyle(p).overflowX; if (o === "auto" || o === "scroll") return true; } return false; };
      const zoom = Number(document.documentElement.dataset.zoom) / 100 || 1;
      const rolagem = Math.max(document.documentElement.scrollWidth, document.body.scrollWidth * zoom);
      if (rolagem > largura + 1) {
        problemas.push(`rolagem horizontal da página: scrollWidth ${rolagem} > janela ${largura}`);
        // diagnóstico: os elementos mais largos que a janela (fora dos contêineres que rolam sozinhos)
        const largos = [...document.body.querySelectorAll("*")]
          .filter((el) => { const r = el.getBoundingClientRect(); return r.width > 0 && r.right > largura + 1 && !ancestralRola(el); })
          .sort((a, b) => b.getBoundingClientRect().right - a.getBoundingClientRect().right).slice(0, 6);
        for (const el of largos) problemas.push(`  mais largo que a janela: ${nome(el)} direita ${Math.round(el.getBoundingClientRect().right)}`);
      }

      const interativos = "a[href], button, input:not([type=hidden]), select, textarea, [role=button], [role=menuitem], [role=option], [role=tab], summary";
      // ancestrais que rolam por conta própria (`auto`/`scroll`) deixam o conteúdo alcançável; os que só cortam (`hidden`/`clip`)
      // não: o elemento precisa caber na caixa do ancestral, senão o pedaço que sai some sem aviso
      const ancestrais = (el: Element) => {
        const cortes: HTMLElement[] = [];
        for (let p = el.parentElement; p && p !== document.body && p !== document.documentElement; p = p.parentElement) {
          const o = getComputedStyle(p).overflowX;
          if (o === "auto" || o === "scroll") return { rolagem: true, cortes };
          if (o === "hidden" || o === "clip") cortes.push(p);
        }
        return { rolagem: false, cortes };
      };
      const visivel = (el: Element) => (el as HTMLElement).checkVisibility({ visibilityProperty: true, opacityProperty: true }) && !el.closest("[inert], [aria-hidden=true]");

      for (const el of document.querySelectorAll(conteudo ? `${interativos}, ${conteudo}` : interativos)) {
        if (!visivel(el)) continue;
        const r = el.getBoundingClientRect();
        if (r.width === 0 || r.height === 0) continue;
        const { rolagem: rola, cortes } = ancestrais(el);
        if (!rola) {
          // só o eixo horizontal: o vertical é corte de propósito nos recolhidos (`.adv` com `grid-template-rows: 0fr`
          // e `.adv-inner` com `overflow: hidden`, como a busca avançada fechada), e o conteúdo recolhido não está na tela de propósito
          const cortado = cortes.find((p) => {
            const c = p.getBoundingClientRect();
            return r.left < c.left - 1 || r.right > c.right + 1;
          });
          if (cortado) problemas.push(`cortado: ${nome(el)} sai de ${nome(cortado)} (esquerda ${Math.round(r.left)}, direita ${Math.round(r.right)}, caixa ${Math.round(cortado.getBoundingClientRect().left)}–${Math.round(cortado.getBoundingClientRect().right)})`);
        }
        if ((r.right > largura + 1 || r.left < -1) && !rola && cortes.length === 0) problemas.push(`fora da tela: ${nome(el)} (esquerda ${Math.round(r.left)}, direita ${Math.round(r.right)}, janela ${largura})`);
      }

      for (const el of document.querySelectorAll("button, input:not([type=hidden], [type=checkbox], [type=radio], [type=file], [type=range], [type=color]), select, textarea")) {
        if (!visivel(el) || el.getBoundingClientRect().width === 0) continue;
        if (/^(outset|inset)$/.test(getComputedStyle(el).borderTopStyle)) problemas.push(`controle sem estilo: ${nome(el)}`);
      }

      // os retângulos de cada texto visível dentro de `raiz` (ignora o só para leitor de tela e o que está fora do fluxo, como contadores sobre o botão)
      const textos = (raiz: Element) => {
        const achados: { el: Element; r: DOMRect }[] = [];
        const passo = document.createTreeWalker(raiz, NodeFilter.SHOW_TEXT);
        const faixa = document.createRange();
        for (let no = passo.nextNode(); no; no = passo.nextNode()) {
          const pai = no.parentElement!;
          if (!no.textContent!.trim() || !visivel(pai) || pai.getBoundingClientRect().width <= 1) continue;
          faixa.selectNodeContents(no);
          for (const r of faixa.getClientRects()) if (r.width > 1) achados.push({ el: pai, r });
        }
        return achados;
      };
      const entre = (el: Element, ate: Element, teste: (s: CSSStyleDeclaration) => boolean) => {
        for (let p: Element | null = el; p && p !== ate; p = p.parentElement) if (teste(getComputedStyle(p))) return true;
        return false;
      };

      for (const el of document.querySelectorAll("button, a.btn, [role=tab], summary")) {
        if (!visivel(el)) continue;
        const caixa = el.getBoundingClientRect();
        if (caixa.width <= 1) continue;
        const estilo = getComputedStyle(el);
        if (estilo.overflowX !== "visible" || estilo.textOverflow === "ellipsis") continue; // corta ou rola de propósito
        const sai = textos(el).find(({ el: pai, r }) => (r.left < caixa.left - 1.5 || r.right > caixa.right + 1.5) && !entre(pai, el, (s) => s.position === "absolute" || s.position === "fixed" || s.overflowX !== "visible"));
        if (sai) problemas.push(`texto sai do botão: ${nome(el)} (texto ${Math.round(sai.r.left)}–${Math.round(sai.r.right)}, botão ${Math.round(caixa.left)}–${Math.round(caixa.right)})`);
      }

      const coluna = document.querySelector(".campo main.cp-col");
      if (coluna) {
        const c = coluna.getBoundingClientRect();
        const folga = getComputedStyle(coluna);
        const esquerda = c.left + parseFloat(folga.paddingLeft) * zoom;
        const direita = c.right - parseFloat(folga.paddingRight) * zoom;
        const solto = (el: Element) => !ancestralRola(el) && !entre(el, coluna, (s) => s.position === "fixed");
        const colado = (r: DOMRect) => r.left < esquerda + 3.5 || r.right > direita - 3.5;
        const achados = textos(coluna).filter(({ el, r }) => colado(r) && solto(el));
        for (const el of coluna.querySelectorAll("*")) {
          const s = getComputedStyle(el);
          const cartao = parseFloat(s.borderLeftWidth) > 0 && parseFloat(s.borderRightWidth) > 0 && s.borderLeftStyle !== "none" && !/rgba\(.*, 0\)|transparent/.test(s.borderLeftColor);
          if (!cartao && !el.matches("button, input, select, textarea")) continue;
          const r = el.getBoundingClientRect();
          if (r.width > 1 && visivel(el) && colado(r) && solto(el)) achados.push({ el, r });
        }
        for (const { el, r } of achados.slice(0, 6)) problemas.push(`colado na margem: ${nome(el)} (${Math.round(r.left)}–${Math.round(r.right)}, coluna ${Math.round(esquerda)}–${Math.round(direita)})`);
      }

      for (const el of document.querySelectorAll(interativos)) {
        if (!(el.closest(navegacao) || (formularios && el.matches(alvosForm))) || !visivel(el)) continue;
        const r = el.getBoundingClientRect();
        if (r.width === 0 || r.height === 0) continue;
        const menor = Math.min(r.width, r.height);
        if (minimo === 44 ? menor <= limite : menor < minimo - 0.5) problemas.push(`alvo pequeno: ${nome(el)} ${Math.round(r.width)}×${Math.round(r.height)}`);
      }
      return problemas;
    },
    { navegacao, minimo, limite: LIMITE_INFERIOR_TOQUE, formularios, alvosForm: ALVOS_FORMULARIO, conteudo, dispositivo },
  );
}

/** Falha o teste com a lista de problemas de layout, se houver. */
export async function verificaLayout(page: Page, opcoes?: OpcoesLayout) {
  expect(await medirLayout(page, opcoes), "problemas de layout").toEqual([]);
}

/** O elemento está visível e dentro da janela, sem depender de rolar a tabela (o valor não pode ficar escondido à direita). `inteiro`: também na vertical (camadas, rodapés). */
export async function verificaNaTela(alvo: Locator, nome = "elemento", { inteiro = false } = {}) {
  await expect(alvo.first(), `${nome} visível`).toBeVisible();
  const caixa = await alvo.first().boundingBox();
  const largura = alvo.page().viewportSize()!.width;
  expect(caixa, `${nome} com caixa`).not.toBeNull();
  expect(caixa!.x, `${nome}: esquerda`).toBeGreaterThanOrEqual(-1);
  expect(caixa!.x + caixa!.width, `${nome}: direita (janela ${largura})`).toBeLessThanOrEqual(largura + 1);
  if (!inteiro) return;
  const altura = alvo.page().viewportSize()!.height;
  expect(caixa!.y, `${nome}: topo`).toBeGreaterThanOrEqual(-1);
  expect(caixa!.y + caixa!.height, `${nome}: base (janela ${altura})`).toBeLessThanOrEqual(altura + 1);
}

/** Barra de abas ou tabela que rola para os lados: tem o aviso de rolagem (`data-mais-dir`) e a aba ativa está à vista. */
export async function verificaAbasRolaveis(page: Page, barra = ".tabs:not(.vertical)") {
  const tabs = page.locator(barra).first();
  const rola = await tabs.evaluate((el) => el.scrollWidth > el.clientWidth + 2);
  if (!rola) return;
  await expect.poll(() => tabs.evaluate((el) => el.hasAttribute("data-mais-dir") || el.hasAttribute("data-mais-esq")), { message: "aviso de rolagem" }).toBe(true);
  const ativa = tabs.locator('[aria-selected="true"], a.on').first();
  if ((await ativa.count()) === 0) return;
  await expect.poll(async () => {
    const [a, t] = [await ativa.boundingBox(), await tabs.boundingBox()];
    return !!a && !!t && a.x >= t.x - 1 && a.x + a.width <= t.x + t.width + 1;
  }, { message: "aba ativa à vista" }).toBe(true);
}

/**
 * Layout das telas em etapas (`.asst`: cadastro, fornecedor, funcionário, primeiro acesso, configuração fiscal; `.cfg`: «Configurar o Nitrous»):
 * `medirLayout` sem a navegação e, dentro da `raiz`, controles na tela e, no toque, alvos de 44 px e campos de 16 px.
 * `raiz` é a caixa das etapas (padrão `.asst`); `geral: false` pula o `medirLayout` (a `.cfg` nunca o rodou); `rolagemLateral` confere também o `<html>` (padrão);
 * `rodape` confere que o texto dos botões do rodapé (`.asst-ab`) não vaza deles.
 */
export async function verificaLayoutAssistente(
  p: Page,
  toque: boolean,
  { raiz = ".asst", geral = true, rolagemLateral = true, rodape = false }: { raiz?: string; geral?: boolean; rolagemLateral?: boolean; rodape?: boolean } = {},
) {
  if (geral) {
    const problemas = await medirLayout(p, { navegacao: ".asst-nao-existe" });
    expect(problemas, problemas.join(" | ")).toEqual([]);
  }
  const r = await p.evaluate(({ limite, toque, rolagemLateral, rodape, raiz }) => {
    const ruins: string[] = [];
    if (rolagemLateral && document.documentElement.scrollWidth > window.innerWidth + 1) ruins.push(`rolagem lateral ${document.documentElement.scrollWidth} > ${window.innerWidth}`);
    for (const el of document.querySelector(raiz)!.querySelectorAll<HTMLElement>("button, a, input, select, textarea, [role=radio]")) {
      const b = el.getBoundingClientRect();
      if (!b.width || !b.height || el.closest("[hidden]") || getComputedStyle(el).visibility === "hidden") continue;
      const nome = (el.getAttribute("aria-label") || el.textContent || el.getAttribute("placeholder") || el.tagName).trim().slice(0, 30);
      if (b.right > window.innerWidth + 1 || b.left < -1) ruins.push(`fora da tela: ${nome}`);
      const t = el as HTMLInputElement;
      const marca = el.tagName === "INPUT" && ["checkbox", "radio", "file"].includes(t.type);
      if (toque && !marca && b.height <= limite) ruins.push(`alvo ${Math.round(b.height)}px: ${nome}`);
      if (toque && /^(INPUT|SELECT|TEXTAREA)$/.test(el.tagName) && !marca && parseFloat(getComputedStyle(el).fontSize) < 16) ruins.push(`fonte < 16px: ${nome}`);
    }
    // o texto dos botões do rodapé cabe neles (a caixa pode estar na tela com o rótulo vazando)
    if (rodape) {
      for (const el of document.querySelectorAll<HTMLElement>(".asst-ab button")) {
        if (el.getBoundingClientRect().width && el.scrollWidth > el.clientWidth + 1) ruins.push(`texto vaza: ${(el.textContent || "").trim().slice(0, 30)}`);
      }
    }
    return ruins;
  }, { limite: LIMITE_INFERIOR_TOQUE, toque, rolagemLateral, rodape, raiz });
  expect(r, r.join("\n")).toEqual([]);
}

export type OpcoesCaixaNaTela = {
  /** Controles cuja altura precisa ser ≥ 44 px no toque (padrão: `button`). */
  alvos?: string;
  /** Confere também que a caixa não sai pela esquerda (`left ≥ -1`). */
  esquerda?: boolean;
  /** Mede só o primeiro elemento do seletor (o padrão exige um só: o Playwright reprova mais de um). */
  primeiro?: boolean;
  /** No computador, repete a medição nestas larguras (altura 900) e restaura a janela; no toque mede só a do perfil. */
  larguras?: number[];
};

/**
 * Caixa dentro da tela nos temas claro e escuro: a direita cabe na largura (+1 px), a página não rola para o lado (+1 px, contra a largura do dispositivo)
 * e, no toque (`pointer: coarse`), os `alvos` têm 44 px ou mais.
 */
export async function verificaCaixaNaTela(page: Page, seletor: string, { alvos = "button", esquerda = false, primeiro = false, larguras }: OpcoesCaixaNaTela = {}) {
  const tamanho = page.viewportSize()!;
  const toque = await page.evaluate(() => matchMedia("(pointer: coarse)").matches);
  const medidas = !toque && larguras ? larguras : [tamanho.width];
  for (const largura of medidas) {
    if (!toque && larguras) await page.setViewportSize({ width: largura, height: 900 });
    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      const caixa = primeiro ? page.locator(seletor).first() : page.locator(seletor);
      const m = await caixa.evaluate((el, alvos) => ({
        esquerda: el.getBoundingClientRect().left,
        direita: el.getBoundingClientRect().right,
        alturas: Array.from(el.querySelectorAll(alvos)).filter((b) => (b as HTMLElement).checkVisibility()).map((b) => b.getBoundingClientRect().height),
      }), alvos);
      if (esquerda) expect(m.esquerda).toBeGreaterThanOrEqual(-1);
      expect(m.direita).toBeLessThanOrEqual(largura + 1);
      await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
      if (toque) for (const altura of m.alturas) conferirAlturaDeToque(altura);
    }
  }
  if (!toque && larguras) await page.setViewportSize(tamanho);
}

/** As 5 larguras do plano de relatórios (computador, tablet e celular), na ordem em que os specs sempre as mediram. */
export const LARGURAS_DO_PLANO = [1920, 1366, 820, 1180, 390] as const;
/** As 7 larguras da regra 12 (computador 1920/1366, tablet 1180/1024/820 e celular 390/360), na ordem em que os specs sempre as mediram. */
export const LARGURAS_COMPLETAS = [1920, 1366, 1180, 1024, 820, 390, 360] as const;

export type OpcoesTodasAsLarguras = {
  /** Larguras a medir, na ordem (padrão: `LARGURAS_DO_PLANO`). */
  larguras?: readonly number[];
  /** Temas de cada largura, na ordem (padrão: `TEMAS`). */
  temas?: readonly Tema[];
  /** Altura da janela em cada largura (padrão: 900; `"atual"` mantém a que a página tinha ao entrar). */
  altura?: number | "atual";
  /** `false` não mexe na janela (perfis de toque, onde o spec mede só a largura do dispositivo); o tema continua sendo aplicado (padrão: `true`). */
  redimensionar?: boolean;
};

/**
 * O laço «largura × tema»: para cada largura troca a janela (`setViewportSize`), para cada tema o aplica (`aplicarTema`) e chama `fn({ width, tema })`;
 * no fim (também se `fn` falhar) restaura a janela que a página tinha ao entrar. Único lugar dos E2E com esse laço (regra `larguras` do corredor de roteiros);
 * quem precisa de passos entre uma largura e outra (abrir a gaveta, recarregar a tela…) marca o laço à mão com `// roteiro:larguras:ok motivo`.
 */
export async function emTodasAsLarguras(
  page: Page,
  fn: (c: { width: number; tema: Tema }) => Promise<void>,
  { larguras = LARGURAS_DO_PLANO, temas = TEMAS, altura = 900, redimensionar = true }: OpcoesTodasAsLarguras = {},
) {
  const original = page.viewportSize();
  try {
    for (const width of larguras) {
      if (redimensionar) await page.setViewportSize({ width, height: altura === "atual" ? original!.height : altura });
      for (const tema of temas) {
        await aplicarTema(page, tema);
        await fn({ width, tema });
      }
    }
  } finally {
    // melhor-esforço: com a página já fechada, a restauração não pode esconder o erro do teste.
    if (redimensionar && original) await page.setViewportSize(original).catch(() => {});
  }
}

/** Contra o que se mede a rolagem lateral: a largura do conteúdo (`cliente`, sem a barra de rolagem), `janela` (`innerWidth`), `dispositivo` (a do perfil, `viewportSize`) ou `visual` (`visualViewport`). */
export type ReferenciaRolagem = "cliente" | "janela" | "dispositivo" | "visual";

export type OpcoesRolagem = {
  /** Contra o que medir (padrão: `cliente`, o mais estrito). */
  referencia?: ReferenciaRolagem;
  /** px aceitos além da referência (padrão: 0). Só os verificadores usam. */
  tolerancia?: number;
  /** Mede também o `scrollWidth` do `<body>` (o maior dos dois). */
  corpo?: boolean;
  /** Repete a medição até passar (`expect.poll`), para layout que ainda assenta. */
  repetir?: boolean;
  /** Mensagem da falha (padrão: «rolagem lateral»); diga em que largura e tema a medida foi feita. */
  mensagem?: string;
};

/** Excesso, em px, da largura do conteúdo da página sobre a referência (≤ 0 = cabe). */
export async function rolagemLateral(page: Page, { referencia = "cliente", corpo = false }: OpcoesRolagem = {}): Promise<number> {
  const dispositivo = page.viewportSize()?.width ?? null;
  return page.evaluate(
    ({ referencia, corpo, dispositivo }) => {
      const d = document.documentElement;
      const conteudo = corpo ? Math.max(d.scrollWidth, document.body.scrollWidth) : d.scrollWidth;
      const largura =
        referencia === "cliente" ? d.clientWidth
        : referencia === "dispositivo" ? (dispositivo ?? window.innerWidth)
        : referencia === "visual" ? (window.visualViewport?.width ?? window.innerWidth)
        : window.innerWidth;
      return conteudo - largura;
    },
    { referencia, corpo, dispositivo },
  );
}

/** Verificador estrito: a página não rola para o lado (0 px). Quem precisa de outra referência ou de repetição passa `opcoes`, sem afrouxar o resto. */
export async function semRolagemLateral(page: Page, { tolerancia = 0, repetir = false, mensagem = "rolagem lateral", ...medida }: OpcoesRolagem = {}) {
  if (repetir) await expect.poll(() => rolagemLateral(page, medida), { message: mensagem }).toBeLessThanOrEqual(tolerancia);
  else expect(await rolagemLateral(page, medida), mensagem).toBeLessThanOrEqual(tolerancia);
}

/** Verificador com +1 px de folga, medido na janela visual (e no `<body>`): para telas em que o arredondamento do toque passa de 0 por 1 px. */
export const semRolagemLateralTolerante = (page: Page, opcoes: OpcoesRolagem = {}) =>
  semRolagemLateral(page, { referencia: "visual", tolerancia: 1, corpo: true, ...opcoes });

export type OpcoesConferirTemas = {
  /** Seletor da navegação medida no toque (padrão: os botões dos modais e telas de 2FA). */
  navegacao?: string;
  /** Conteúdo que também deve caber na largura (padrão: o modal e o cartão de entrada). */
  conteudo?: string;
};

/**
 * Captura a página inteira e espera o modo da interface voltar. Numa tela que rola, a captura muda a janela por um instante e o `data-ui` passa
 * por «desktop»; a volta chega no quadro seguinte, e uma medição feita antes disso acharia os alvos do computador.
 */
export async function capturaInteira(page: Page, caminho: string) {
  const html = page.locator("html");
  const modo = await html.getAttribute("data-ui");
  await page.screenshot({ path: caminho, fullPage: true });
  if (modo) await expect(html).toHaveAttribute("data-ui", modo);
}

/**
 * Confere a tela aberta nos dois temas: no toque, `verificaLayout` (formulários, alvos de 44 px e conteúdo na largura); em ambos, a captura em
 * `info.outputPath(`${nome}-${tema}.png`)`. Volta ao tema claro no fim. O padrão é o dos modais e telas de 2FA (`.modal`, `.auth`).
 */
export async function conferirNosTemas(page: Page, info: TestInfo, nome: string, { navegacao = ".modal .btn, .modal .icon-btn, .auth .btn, .dfa-link", conteudo = ".modal, .auth-card" }: OpcoesConferirTemas = {}) {
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    if (perfil(info).toque) await verificaLayout(page, { formularios: true, navegacao, conteudo });
    await capturaInteira(page, info.outputPath(`${nome}-${tema}.png`));
  }
  await aplicarTema(page, "light");
}

/** Em todas as larguras e temas, a página não rola para o lado (a janela como referência, repetindo até assentar): o laço que 13 specs escreviam à mão. */
export const semEstouroEmTodas = (page: Page, opcoes?: OpcoesTodasAsLarguras) =>
  emTodasAsLarguras(page, ({ width, tema }) => semRolagemLateral(page, { referencia: "janela", repetir: true, mensagem: `Estouro horizontal em ${width}px / ${tema}` }), opcoes);

export type OpcoesVerificarTela = {
  /** Seletor do contêiner principal a auditar (padrão: diálogo aberto visível, senão `main`). */
  escopo?: string;
  /** Conteúdo extra verificado contra corte/estouro horizontal além dos controles interativos. */
  conteudo?: string;
  /** Seletores da navegação cujos alvos de toque precisam ter ≥ 44 px (padrão: `.top, .gv`). */
  navegacao?: string;
  /** Quantos passos de Tab verificar no computador para foco visível e ordem lógica (padrão: 6). */
  passosTeclado?: number;
};

const CONTEUDO_PADRAO = "h1, h2, h3, h4, p, label, .status, .ap-chip, .seg-aviso, .aprov-caixa, .pol-cartao";

/**
 * Conferência visual e de acessibilidade nos 7 tamanhos (1920/1366 no mouse; 1180/1024/820/390/360 nos perfis de toque) e 2 temas:
 * - sem rolagem horizontal nem elementos/textos cortados (`medirLayout` + texto transbordando dentro de botões/abas);
 * - no toque: alvos interativos ≥ 44 px (inclusive rótulos de caixas de seleção);
 * - no computador: sem `tabindex > 0`, foco visível (`:focus-visible` com contorno/sombra) e ordem lógica de Tab;
 * - anexa as capturas (`<nome>-<largura>px-<tema>.png`) ao relatório do Playwright.
 */
export async function verificarTelaResponsiva(
  page: Page,
  info: TestInfo,
  nome: string,
  { escopo, conteudo = CONTEUDO_PADRAO, navegacao = ".top, .gv", passosTeclado = 6 }: OpcoesVerificarTela = {},
) {
  const p = perfil(info);
  try {
    await emTodasAsLarguras(
      page,
      async ({ width, tema }) => {
        const ctx = `${nome} (${width}px, ${tema})`;
        const problemas = await medirLayout(page, { navegacao, minimo: p.toque ? 44 : 0, formularios: p.toque, conteudo });
        expect(problemas, `layout em ${ctx}`).toEqual([]);

        const extras = await page.evaluate(
          ({ escopoSeletor, toque, limite }) => {
            const visivel = (el: Element) =>
              (el as HTMLElement).checkVisibility({ visibilityProperty: true, opacityProperty: true }) && !el.closest("[inert], [aria-hidden=true], [hidden]");
            const nomeEl = (el: Element) => {
              const t = (el.getAttribute("aria-label") || el.textContent || "").trim().replace(/\s+/g, " ").slice(0, 40);
              return `<${el.tagName.toLowerCase()}${el.className && typeof el.className === "string" ? "." + el.className.split(" ")[0] : ""}> "${t}"`;
            };
            const dialogos = [...document.querySelectorAll("[role=dialog]")].filter(visivel);
            const raiz = (escopoSeletor ? document.querySelector(escopoSeletor) : dialogos.at(-1) ?? document.querySelector("main")) ?? document.body;
            const erros: string[] = [];

            // Botões, abas e sumários sem texto cortado/transbordando da própria caixa.
            for (const el of raiz.querySelectorAll("button, a.btn, [role=tab], summary")) {
              if (!visivel(el)) continue;
              const r = el.getBoundingClientRect();
              if (r.width === 0 || r.height === 0) continue;
              const cs = getComputedStyle(el);
              if (cs.textOverflow === "ellipsis") continue;
              if (el.scrollWidth > el.clientWidth + 2) erros.push(`texto cortado/estourado em ${nomeEl(el)}: scrollWidth ${el.scrollWidth} > clientWidth ${el.clientWidth}`);
            }

            if (toque) {
              // Alvos de toque ≥ 44 px dentro do escopo (exceto .linha-abrir/.lk-linha, que ampliam a área clicável via ::after).
              const controles = "button:not(.linha-abrir), a.btn, [role=tab], [role=switch], summary, input:not([type=hidden],[type=checkbox],[type=radio],[type=file]), select, textarea";
              for (const el of raiz.querySelectorAll(controles)) {
                if (!visivel(el)) continue;
                const r = el.getBoundingClientRect();
                if (r.width === 0 || r.height === 0) continue;
                const menor = Math.min(r.width, r.height);
                if (menor <= limite) erros.push(`alvo de toque < 44px em ${nomeEl(el)}: ${Math.round(r.width)}×${Math.round(r.height)}`);
              }
              for (const cb of raiz.querySelectorAll('input[type="checkbox"], input[type="radio"]')) {
                if (!visivel(cb)) continue;
                const alvo = cb.closest("label") ?? cb;
                const r = alvo.getBoundingClientRect();
                if (r.width === 0 || r.height === 0) continue;
                if (Math.min(r.width, r.height) <= limite) erros.push(`alvo de seleção < 44px em ${nomeEl(alvo)}: ${Math.round(r.width)}×${Math.round(r.height)}`);
              }
            } else {
              // No computador: nenhum tabindex positivo quebrando a ordem natural do DOM.
              for (const el of raiz.querySelectorAll<HTMLElement>("[tabindex]")) {
                if (!visivel(el)) continue;
                if (el.tabIndex > 0) erros.push(`tabindex positivo (${el.tabIndex}) em ${nomeEl(el)}`);
              }
            }
            return erros;
          },
          { escopoSeletor: escopo ?? null, toque: p.toque, limite: LIMITE_INFERIOR_TOQUE },
        );
        expect(extras, `controles em ${ctx}`).toEqual([]);

        if (!p.toque && passosTeclado > 0) {
          // Foco visível e ordem lógica do teclado (Tab) no computador, nos dois temas.
          const inicio = await page.evaluate((escopoSeletor) => {
            const visivel = (el: Element) =>
              (el as HTMLElement).checkVisibility({ visibilityProperty: true, opacityProperty: true }) && !el.closest("[inert], [aria-hidden=true], [hidden]");
            const dialogos = [...document.querySelectorAll("[role=dialog]")].filter(visivel);
            const raiz = (escopoSeletor ? document.querySelector(escopoSeletor) : dialogos.at(-1) ?? document.querySelector("main")) ?? document.body;
            const focaveis = [...raiz.querySelectorAll<HTMLElement>("a[href], button:not(:disabled), input:not(:disabled):not([type=hidden]), select:not(:disabled), textarea:not(:disabled), summary, [tabindex]:not([tabindex='-1'])")]
              .filter((el) => visivel(el) && el.tabIndex >= 0 && el.getBoundingClientRect().width > 0 && el.getBoundingClientRect().height > 0);
            if (focaveis.length < 2) return { ok: false, ehDialogo: dialogos.length > 0 };
            focaveis[0].focus();
            (window as unknown as Record<string, unknown>).__perm32Raiz = raiz;
            (window as unknown as Record<string, unknown>).__perm32Prev = focaveis[0];
            (window as unknown as Record<string, unknown>).__perm32Primeiro = focaveis[0];
            return { ok: true, ehDialogo: raiz.matches("[role=dialog]"), total: focaveis.length };
          }, escopo ?? null);

          if (inicio.ok) {
            const limitePassos = Math.min(passosTeclado, (inicio.total ?? 2) - 1);
            for (let i = 0; i < limitePassos; i++) {
              await page.keyboard.press("Tab");
              const passo = await page.evaluate((ehDialogo) => {
                const w = window as unknown as Record<string, HTMLElement | null>;
                const raiz = w.__perm32Raiz;
                const prev = w.__perm32Prev;
                const primeiro = w.__perm32Primeiro;
                const curr = document.activeElement as HTMLElement | null;
                if (!raiz || !prev || !curr || curr === document.body) return { fim: true, erro: "" };
                if (!raiz.contains(curr)) return { fim: true, erro: "" };
                const nomeEl = `<${curr.tagName.toLowerCase()}> "${(curr.getAttribute("aria-label") || curr.textContent || "").trim().slice(0, 30)}"`;
                if (curr === prev) return { fim: true, erro: `foco preso em ${nomeEl}` };
                const adiante = Boolean(prev.compareDocumentPosition(curr) & Node.DOCUMENT_POSITION_FOLLOWING);
                const envolveuDialogo = ehDialogo && curr === primeiro;
                if (!adiante && !envolveuDialogo) return { fim: true, erro: `ordem do Tab voltou para ${nomeEl}` };
                const cs = getComputedStyle(curr);
                const contornoVisivel = (cs.outlineStyle !== "none" && parseFloat(cs.outlineWidth) >= 1) || cs.boxShadow !== "none";
                if (!curr.matches(":focus-visible") || !contornoVisivel) {
                  return { fim: true, erro: `foco sem indicador visível em ${nomeEl} (focus-visible=${curr.matches(":focus-visible")}, outline=${cs.outlineWidth} ${cs.outlineStyle})` };
                }
                w.__perm32Prev = curr;
                return { fim: envolveuDialogo, erro: "" };
              }, inicio.ehDialogo);
              expect(passo.erro, `teclado em ${ctx} (passo ${i + 1})`).toBe("");
              if (passo.fim) break;
            }
            await page.evaluate(() => {
              (document.activeElement as HTMLElement | null)?.blur();
              const w = window as unknown as Record<string, unknown>;
              delete w.__perm32Raiz;
              delete w.__perm32Prev;
              delete w.__perm32Primeiro;
            });
          }
        }

        const captura = await page.screenshot({ fullPage: true });
        await info.attach(`${nome}-${width}px-${tema}.png`, { body: captura, contentType: "image/png" });
      },
      { larguras: p.larguras, redimensionar: !p.toque },
    );
  } finally {
    await aplicarTema(page, "light").catch(() => {});
  }
}

/**
 * O que não está ao alcance no dock lateral: o módulo (ou o botão dos nomes) coberto ou cortado, sem rolar, e o dock por cima
 * do cabeçalho. Lista vazia: cabe inteiro (MENU-62).
 */
export async function foraDoDock(page: Page): Promise<string[]> {
  const dock = page.locator("nav.dock");
  await expect(dock).toBeVisible();
  await dock.evaluate(async (el) => void (await Promise.all(el.getAnimations().map((a) => a.finished))));
  return dock.evaluate((nav) => {
    const fora = Array.from(nav.querySelectorAll<HTMLElement>(".dock-item, .dock-recolher"))
      .filter((el) => {
        const r = el.getBoundingClientRect();
        const alvo = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
        return !alvo || !el.contains(alvo);
      })
      .map((el) => el.getAttribute("aria-label") ?? el.className);
    const topo = document.querySelector("header.top")!.getBoundingClientRect().bottom;
    if (nav.getBoundingClientRect().top < topo - 0.5) fora.push("por cima do cabeçalho");
    return fora;
  });
}

/** Quanto o elemento está fora de um quadro que rola de lado: a maior sobra entre os ancestrais com rolagem. */
export const sobraLateral = (alvo: Locator) =>
  alvo.evaluate((e) => {
    let maior = 0;
    for (let p = e.parentElement; p; p = p.parentElement) if (["auto", "scroll"].includes(getComputedStyle(p).overflowX)) maior = Math.max(maior, p.scrollWidth - p.clientWidth);
    return maior;
  });

/** A tabela ou a ação cabe no quadro: fica à vista sem arrastar de lado. */
export async function semArrastar(alvo: Locator, onde: string) {
  await expect.poll(() => sobraLateral(alvo), { message: `rolagem lateral dentro da tela: ${onde}` }).toBeLessThanOrEqual(1);
}

/** Quantas linhas o texto ocupa dentro da caixa e se sobrou trecho escondido (reticências ou corte). */
export const linhasDoTexto = (alvo: Locator) =>
  alvo.evaluate((el) => {
    const fim = el.getBoundingClientRect().bottom;
    const topos: number[] = [];
    const textos = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    for (let n = textos.nextNode(); n; n = textos.nextNode()) {
      const trecho = document.createRange();
      trecho.selectNodeContents(n);
      for (const q of trecho.getClientRects()) if (q.width > 0 && q.top < fim - 2 && !topos.some((t) => Math.abs(t - q.top) < q.height / 2)) topos.push(q.top);
    }
    return { linhas: topos.length, cortado: (el.clientHeight > 0 && el.scrollHeight > el.clientHeight + 1) || (el.clientWidth > 0 && el.scrollWidth > el.clientWidth + 1) };
  });
