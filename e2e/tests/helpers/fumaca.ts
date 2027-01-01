import { expect, test, type Locator, type Page } from "@playwright/test";
import { assentar, semEsqueleto } from "./esperas";
import { semRolagemLateral, verificaLayout } from "./layout";
import { vigiarErrosDaPagina } from "./erros-pagina";

// Fumaça por rota (COV-02): abre a rota, espera o título, e confirma sem erro no console, sem rolagem lateral, com o foco inicial
// no lugar (nada de campo de texto tomando o foco ao abrir, o que abriria o teclado no toque) e sem alvo de toque pequeno.
// «Foco inicial» aqui = só isso: o app não move o foco ao navegar, então confere que nada o toma (campo digitável com foco ou diálogo
// aberto); não confere o foco em um alvo específico. Usado por mobile-fumaca-*.spec.ts (COV-02a e COV-02b).

export type RotaFumaca = {
  caminho: string;
  titulo: string | RegExp;
  /** Nível do título: 1 (padrão) ou 2, para telas que só têm <h2> (ex.: a gestão de prospecção); `null` aceita qualquer nível. */
  nivel?: 1 | 2 | null;
  /** Rotas de edição: o campo vem preenchido com o dado criado por API. */
  preenchido?: { campo: Locator; valor: string };
  /** Elemento que precisa estar visível logo depois do título (ex.: a carga de entrega carregada). */
  esperar?: Locator;
  /** Erros de console esperados nesta rota (ex.: o 404 da consulta de um link de teste inválido). */
  tolera?: RegExp;
};

/** Passa a juntar os erros de página e de console; `erros.length = 0` limpa entre as rotas. */
export function vigiarConsole(page: Page): string[] {
  const { erros } = vigiarErrosDaPagina(page, { prefixo: "pageerror: " });
  page.on("console", (m) => m.type() === "error" && erros.push(`console: ${m.text()}`));
  return erros;
}

/** Confere uma rota; devolve os erros de console dela (já sem os tolerados), com o caminho na frente. */
export async function confereRota(page: Page, rota: RotaFumaca, erros: string[], minimo: number): Promise<string[]> {
  const { caminho, titulo, nivel = 1, esperar, preenchido, tolera } = rota;
  let achados: string[] = [];
  // o passo não leva id nem token (o relatório fica igual entre as rodadas)
  await test.step(caminho.replace(/[0-9a-f]{8}-[0-9a-f-]{27}/g, "$id").replace(/\/(cotacao|d|consentimento)\/[\w-]{20,}/, "/$1/$token"), async () => {
    erros.length = 0;
    await page.goto(caminho);
    await expect(page.getByRole("heading", { ...(nivel && { level: nivel }), name: titulo }).first()).toBeVisible();
    if (esperar) await expect(esperar).toBeVisible();
    await semEsqueleto(page);
    await assentar(page);
    expect(new URL(page.url()).pathname).toBe(caminho.split("?")[0]);
    if (preenchido) await expect(preenchido.campo).toHaveValue(preenchido.valor);
    const foco = await page.evaluate(() => {
      const a = document.activeElement as HTMLElement | null;
      return {
        tag: a?.tagName ?? "",
        digitavel: !!a && (a.matches("input:not([type=checkbox], [type=radio], [type=button], [type=submit]), textarea, select") || a.isContentEditable),
        dialogo: [...document.querySelectorAll("[role=dialog]")].some((d) => !d.closest("[aria-hidden=true]") && d.checkVisibility({ visibilityProperty: true })), // a paleta fechada fica montada, escondida
      };
    });
    expect(foco.digitavel, `foco inicial em <${foco.tag}> digitável`).toBe(false);
    expect(foco.dialogo, "diálogo aberto ao entrar").toBe(false);
    await semRolagemLateral(page, { mensagem: "rolagem lateral" });
    await verificaLayout(page, { minimo });
    achados = erros.filter((e) => !(tolera && tolera.test(e))).map((e) => `${caminho}: ${e}`);
  });
  return achados;
}
