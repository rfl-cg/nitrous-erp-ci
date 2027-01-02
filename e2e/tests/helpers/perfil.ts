import type { Browser, BrowserContext, BrowserContextOptions, TestInfo } from "@playwright/test";

export type OpcoesContexto = {
  /** Padrão: o `baseURL` do projeto (use para apontar a um build de produção, como a PWA). */
  baseURL?: string;
  permissions?: string[];
  geolocation?: { latitude: number; longitude: number; accuracy?: number };
  storageState?: BrowserContextOptions["storageState"];
  reducedMotion?: BrowserContextOptions["reducedMotion"];
  /** "block" quando o spec simula a recusa na rota e toda chamada precisa passar por ela. */
  serviceWorkers?: BrowserContextOptions["serviceWorkers"];
  /** Janela do desktop, que não traz `viewport` no perfil (os perfis de toque trazem e mandam). */
  viewportPadrao?: { width: number; height: number };
  /** A janela do computador, 1366 × 768 no mouse (TEST-48/73); no toque manda a do perfil. Decide pelo `hasTouch`, não pelo nome do projeto. Vale o `viewportPadrao`, se vier junto. */
  desktop?: boolean;
  /** Fuso do aparelho; padrão America/Sao_Paulo. Só para provar o que acontece com o aparelho fora de Brasília (ROB-152). */
  timezoneId?: string;
};

const JANELA_DESKTOP = { width: 1366, height: 768 };

/** Contexto novo com a janela, o toque e a escala do perfil de teste atual, em pt-BR e no fuso de São Paulo. */
export async function contextoDoPerfil(browser: Browser, info: TestInfo, { baseURL, viewportPadrao, desktop, ...extras }: OpcoesContexto = {}): Promise<BrowserContext> {
  const u = info.project.use;
  return browser.newContext({ baseURL: baseURL ?? u.baseURL, viewport: u.viewport ?? viewportPadrao ?? (desktop ? JANELA_DESKTOP : undefined), hasTouch: u.hasTouch, isMobile: u.isMobile, deviceScaleFactor: u.deviceScaleFactor, locale: "pt-BR", timezoneId: "America/Sao_Paulo", ...extras });
}

/**
 * Perfil do teste derivado da janela e do toque, não do nome do projeto: um perfil novo (celular-pequeno, tablet-1024…)
 * herda a regra certa sem editar cada spec. Regras do app: toque (ou janela) < 768 px = celular; toque ≥ 768 = tablet;
 * tablet < 900 px esconde colunas de prioridade 2 e usa índice em linha.
 */
export function perfil(info: TestInfo) {
  const largura = info.project.use.viewport?.width ?? 1280;
  const toque = !!info.project.use.hasTouch;
  return {
    largura,
    toque,
    /** As larguras que o teste confere: o computador, nas duas de sempre; o toque, só a da janela do perfil. */
    larguras: toque ? [largura] : [1920, 1366],
    celular: toque && largura < 768,
    tabletEstreito: toque && largura >= 768 && largura < 900,
  };
}
