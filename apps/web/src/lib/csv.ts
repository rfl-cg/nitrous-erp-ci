// Exportação CSV (ROB-29): o único lugar que monta célula, linha e arquivo, e que lê a lista inteira, página a página.
// A guarda `scripts/check-formatadores.mjs` reprova a célula escrita à mão (`"${v.replaceAll('"', '""')}"`) nas telas.
import { rodarUmaVez, type GuardaAcao } from "./acao-unica.ts";
import { msgErroSimples } from "./erro.ts";
import { salvarArquivo } from "./format.ts";
import { inteiro } from "./numeros.ts";

export type CelulaCsv = string | number | null | undefined;

// As exceções e o gatilho são os mesmos de `planilha.SeguroCSV` (Go); a tabela de casos
// `api/internal/platform/planilha/testdata/formula.json` é lida pelos testes dos dois lados (DUP-77).
/** Número com ou sem sinal (`-12,50`, `+3`, `-1.234,56`): só dígitos, ponto e vírgula, com pelo menos um dígito. */
const NUMERO = /^[+-]?[\d.,]*\d[\d.,]*$/;
/** Telefone internacional (`+55 (75) 99104-9960`): `+` seguido só de dígitos, espaço, parênteses, ponto e hífen (o `\s` do Go). */
const TELEFONE = /^\+[\d\t\n\f\r ().-]+$/;
/**
 * Texto que a planilha leria como fórmula: começa com = + - @ (mesmo depois de espaços), tab ou retorno; também depois de
 * apóstrofos (`'=x` sai com dois e volta `'=x` na importação).
 */
const FORMULA = /^'*(?:\s*[=+\-@]|[\t\r])/;

/**
 * Uma célula entre aspas, com as aspas de dentro dobradas. Texto que viraria fórmula no Excel ganha um apóstrofo na
 * frente, que o mantém como texto; número e telefone internacional não são tocados. Vazio, `null` e `undefined` viram `""`.
 */
export function celulaCsv(v: CelulaCsv): string {
  const t = v === null || v === undefined ? "" : String(v);
  const seguro = FORMULA.test(t) && !NUMERO.test(t) && !TELEFONE.test(t) ? "'" + t : t;
  return `"${seguro.replaceAll('"', '""')}"`;
}

export type OpcoesCsv = { separador?: string; quebra?: string };

/** O texto do arquivo, com o BOM na frente (o Excel reconhece o UTF-8 e os acentos). */
export function montarCsv(linhas: CelulaCsv[][], { separador = ";", quebra = "\r\n" }: OpcoesCsv = {}): string {
  return "﻿" + linhas.map((l) => l.map(celulaCsv).join(separador)).join(quebra);
}

export const blobCsv = (linhas: CelulaCsv[][], opcoes?: OpcoesCsv) => new Blob([montarCsv(linhas, opcoes)], { type: "text/csv;charset=utf-8" });

/** Monta o CSV e entrega o arquivo (download no computador, seletor do aparelho no toque, via `salvarArquivo`). */
export const salvarCsv = (linhas: CelulaCsv[][], nome: string, opcoes?: OpcoesCsv) => salvarArquivo(blobCsv(linhas, opcoes), nome);

export type PaginaCsv<T> = { items?: T[] | null; total: number };

/**
 * Lê a lista inteira, página a página, até o `total` (ou uma página vazia). Passou do `maximo`, para nele e avisa
 * «Exportadas N de M» em vez de cortar calado. Conta as linhas recebidas, não `página × porPagina`: se a rota devolver
 * menos por página do que o pedido, segue lendo.
 */
export async function lerTodasAsPaginas<T>(
  buscar: (page: number, perPage: number) => Promise<PaginaCsv<T>>,
  { porPagina = 500, maximo = 50_000, avisar }: { porPagina?: number; maximo?: number; avisar?: (mensagem: string) => void } = {},
): Promise<T[]> {
  const itens: T[] = [];
  let total = 0;
  for (let page = 1; ; page++) {
    const r = await buscar(page, porPagina);
    const lote = r.items ?? [];
    total = r.total;
    itens.push(...lote);
    if (!lote.length || itens.length >= total || itens.length >= maximo) break;
  }
  if (itens.length > maximo) itens.length = maximo;
  if (itens.length >= maximo && total > itens.length) avisar?.(`Exportadas ${inteiro(itens.length)} de ${inteiro(total)}.`);
  return itens;
}

/** Aviso de que a exportação longa segue andando (aparece só se passar de `esperaAvisoMs`). */
export const MSG_PREPARANDO_PLANILHA = "Preparando a planilha…";

/** A mesma guarda do `rodarUmaVez` (`lib/acao-unica.ts`). */
export type GuardaExportacao = GuardaAcao;

export type OpcoesExportacao = {
  /** Texto do erro quando não vem da API (mesmo papel do `padrao` de `msgErroSimples`). */
  mensagemErro: string;
  /** Liga e desliga o estado de ocupado da tela. */
  aoMudar: (exportando: boolean) => void;
  /** O `toast` da tela. */
  avisar: (mensagem: string, tipo?: "ok" | "erro") => void;
  esperaAvisoMs?: number;
  /** Texto do aviso de espera (padrão: «Preparando a planilha…»). */
  avisoEspera?: string;
};

/**
 * ROB-29b: núcleo do `useExportarCsv` (`ui/useExportarCsv.ts`), sem React, para o teste de node.
 * Um clique enquanto a exportação anterior roda é ignorado (a `guarda` vale entre renderizações; o toque duplo no celular
 * chega antes de o botão ficar `disabled`). Passou de `esperaAvisoMs`, avisa «Preparando a planilha…». A falha vira `toast`
 * de erro em vez de promessa rejeitada sem aviso, e o estado de ocupado sempre volta a `false`. Nunca rejeita. Devolve `false`
 * quando o clique foi ignorado (outra exportação rodando) e `true` quando rodou (mesmo que tenha falhado): quem chama em
 * laço (baixar vários arquivos) usa isto para esperar a vez em vez de pular um item sem aviso.
 */
export function exportarUmaVez(guarda: GuardaExportacao, gerar: () => Promise<void>, { mensagemErro, aoMudar, avisar, esperaAvisoMs = 1000, avisoEspera = MSG_PREPARANDO_PLANILHA }: OpcoesExportacao): Promise<boolean> {
  // A trava (ignorar o 2.º clique, liberar sempre) é a do `rodarUmaVez`; aqui ficam só o aviso de espera e o toast de erro.
  return rodarUmaVez(
    guarda,
    async () => {
      const aviso = setTimeout(() => avisar(avisoEspera), esperaAvisoMs);
      try {
        await gerar();
      } catch (e) {
        avisar(msgErroSimples(e, mensagemErro), "erro");
      } finally {
        clearTimeout(aviso);
      }
    },
    { aoMudar },
  );
}

/** Aviso de espera dos arquivos que vêm prontos da API (xlsx, CSV, XML, PDF, retorno de boleto). */
export const MSG_PREPARANDO_ARQUIVO = "Preparando o arquivo…";

export type OpcoesBaixarArquivo = Omit<OpcoesExportacao, "mensagemErro" | "avisoEspera"> & {
  /** Texto do erro quando não vem da API (o `padrao` do `msgErroSimples`). */
  falha: string;
  /** `toast` de sucesso depois de salvar; sem ele, a tela não avisa (o navegador já mostra o download). */
  sucesso?: string;
  /** Troca o nome que a API sugeriu (recebe o nome sugerido). */
  nomeArquivo?: (sugerido: string) => string;
  /** Quem entrega o arquivo ao usuário (padrão: `salvarArquivo`); existe para o teste de node. */
  salvar?: (blob: Blob, nome: string) => void;
};

/**
 * DUP-192: núcleo do `useBaixarArquivo` (`ui/useBaixarArquivo.ts`), por cima de `exportarUmaVez` (a mesma guarda do
 * `useExportarCsv`): baixa (`obter` é o `api.download`), salva uma vez e avisa o sucesso. Segundo clique enquanto roda
 * é ignorado; a falha vira `toast` de erro com o texto de `falha`. Nunca rejeita.
 */
export function baixarUmaVez(guarda: GuardaExportacao, obter: () => Promise<{ blob: Blob; nome: string }>, { falha, sucesso, nomeArquivo, salvar = salvarArquivo, ...opcoes }: OpcoesBaixarArquivo): Promise<boolean> {
  return exportarUmaVez(
    guarda,
    async () => {
      const { blob, nome } = await obter();
      salvar(blob, nomeArquivo ? nomeArquivo(nome) : nome);
      if (sucesso) opcoes.avisar(sucesso);
    },
    { ...opcoes, mensagemErro: falha, avisoEspera: MSG_PREPARANDO_ARQUIVO },
  );
}

/** O que o `useBaixarArquivo` pede a um cliente da API (`api`, `apiEmpresa`): o `download` do `@nitrous/api-client`. */
export type ClienteDownload = { download(caminho: string, corpo?: unknown, nomePadrao?: string, opcoes?: { cabecalhos?: Record<string, string> }): Promise<{ blob: Blob; nome: string }> };

/** DUP-202: baixa pelo cliente escolhido (`api` da pessoa ou `apiEmpresa` do contador); `corpo` faz a chamada por POST. */
export function baixarDoCliente<K extends string>(clientes: Record<K, ClienteDownload>, cliente: K, caminho: string, { corpo, nomePadrao, cabecalhos }: { corpo?: unknown; nomePadrao?: string; cabecalhos?: Record<string, string> } = {}) {
  return cabecalhos ? clientes[cliente].download(caminho, corpo, nomePadrao, { cabecalhos }) : clientes[cliente].download(caminho, corpo, nomePadrao);
}

/**
 * DUP-192: para quem baixa vários arquivos em laço (`for … await`): repete `tentar` enquanto devolver `false` (clique
 * ignorado porque outro download roda), esperando `pausaMs`, até `maximo` tentativas. Assim nenhum item é pulado em silêncio.
 * Devolve `true` se rodou (mesmo que o arquivo tenha falhado: o erro já foi avisado) e `false` se desistiu.
 */
export async function esperarVez(tentar: () => Promise<boolean>, { pausaMs = 200, maximo = 150 }: { pausaMs?: number; maximo?: number } = {}): Promise<boolean> {
  for (let i = 0; i < maximo; i++) {
    if (await tentar()) return true;
    await new Promise((r) => setTimeout(r, pausaMs));
  }
  return false;
}
