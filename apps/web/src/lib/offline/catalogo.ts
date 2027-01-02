// Sincronização do catálogo de campo (LX-00a): baixa `GET /campo/catalogo` para o IndexedDB.
// A primeira vez traz tudo; depois só o delta (`desde` = `sincronizado_em` da resposta anterior), com os `removidos`.
// Quem usa o catálogo online continua perguntando ao servidor (preço e saldo frescos); o que está aqui é o que a tela mostra sem sinal.
import type { Schemas } from "@nitrous/api-client";
import { colecao, meta, quandoApagarDados, type Escopo } from "./armazem";
import { ehErroDeRede, falhouUmRecurso, marcarOk, marcarSincronizando, marcarUltimaSync } from "./rede";

export type ItemCampo = Schemas["CampoItem"];
export type RespostaCatalogo = Schemas["CatalogoCampo"];
/** `sincronizar`, `apos`, `ate` e `versao`: o modo sincronização do servidor (ordem estável por cursor até um corte fixo, VC-01). */
export type ConsultaCatalogo = { desde?: string; page?: number; per_page?: number; sincronizar?: boolean; apos?: string; ate?: string; versao?: number };

/** O que o aparelho sabe do próprio catálogo. */
export type MetaCatalogo = {
  /** Valor para o `desde` da próxima rodada (relógio do servidor). */
  sincronizado_em: string;
  /** Quando esta rodada terminou aqui (relógio do aparelho): é a hora que o vendedor vê. */
  baixado_em: string;
  visao_completa: boolean;
  /** O interruptor de estoque da empresa (UX-58). Sem o campo (cache de antes) vale ligado, como hoje; a próxima rodada o completa. */
  filtrar_estoque?: boolean;
  /** Versão do catálogo da empresa que este aparelho tem; se o servidor tem outra, a sincronização recomeça do zero. */
  versao?: number;
  /** O formato do cache (`ESQUEMA_CATALOGO`) quando foi baixado; sem o campo é o de antes (1). */
  esquema?: number;
};

/**
 * O formato dos itens guardados. Sobe quando o servidor passa a mandar um campo que o delta não reenvia (o delta só traz o que mudou): o
 * aparelho com um esquema menor baixa tudo de novo na próxima sincronia, em vez de esperar cada item mudar. 2: `sem_saldo_ok` (UX-57). 3: `codigo_barras` de cada variação (ROB-96). 4: `busca_extra`, o NCM e a marca do item (ROB-100). 5: `alternativas` e `validades` (ALT-01b). 6: o vendedor restrito passa a receber o item sem saldo com alternativo (CAMPO-01). 7: `da_loja` em cada preço (tabela própria da loja, gestaoclick-63). 8: o preço de cada tabela já vem com as regras de preço (REGRAS-78).
 */
export const ESQUEMA_CATALOGO = 8;

const POR_PAGINA = 500;
const MAX_PAGINAS = 200;

/**
 * O cache do aparelho nunca guarda custo (vendas-campo.md §9): se o aparelho se perde, ninguém leva o preço de compra. O servidor já não
 * manda custo na sincronização; isto garante que nada passe (resposta antiga, outro servidor, cache de antes da correção).
 */
export const semCusto = (i: ItemCampo): ItemCampo => {
  if (!("custo" in i)) return i;
  const { custo: _custo, ...resto } = i;
  return resto as ItemCampo;
};

export const itensLocais = (e: Escopo) => colecao<ItemCampo>("catalogo", e);
export const metaCatalogo = (e: Escopo) => meta<MetaCatalogo>("catalogo", e);

// O catálogo do aparelho na memória da aba (VC-12): sem sinal cada tecla da busca faz 3 consultas, e ler o IndexedDB inteiro
// (milhares de itens) a cada uma custa mais que a busca. Vale até a próxima rodada que gravar ou o «apagar dados do aparelho».
const emMemoria = new Map<string, Promise<ItemCampo[]>>();
const donoDe = (e: Escopo) => `${e.user_id}:${e.loja_id}`;
quandoApagarDados(() => emMemoria.clear());
export function itensEmMemoria(e: Escopo): Promise<ItemCampo[]> {
  let p = emMemoria.get(donoDe(e));
  if (!p) {
    p = itensLocais(e).listar().then((l) => l.map(semCusto));
    emMemoria.set(donoDe(e), p);
  }
  return p;
}

/** `parcial`: a rodada parou no teto de páginas sem chegar ao fim; o que veio foi guardado, mas o «sincronizado_em» não (a próxima rodada recomeça). */
export type ResultadoSync = { itens: number; removidos: number; completo: boolean; baixado_em: string; parcial?: boolean };

const emCurso = new Map<string, Promise<ResultadoSync>>();

/** Uma rodada de sincronização (chamadas simultâneas do mesmo dono dividem a mesma). `buscar` é o servidor (`sincronizarCatalogoDoServidor`, em `buscas-api.ts`, ou o falso do teste); erros de rede derrubam o estado para «sem sinal» e sobem. */
export function sincronizarCatalogo(e: Escopo, buscar: (q: ConsultaCatalogo) => Promise<RespostaCatalogo>): Promise<ResultadoSync> {
  const dono = `${e.user_id}:${e.loja_id}`;
  let p = emCurso.get(dono);
  if (!p) {
    p = rodada(e, buscar).finally(() => emCurso.delete(dono));
    emCurso.set(dono, p);
  }
  return p;
}

type Baixado = { itens: ItemCampo[]; removidos: Set<string>; primeira: RespostaCatalogo; terminou: boolean };

/** Todas as páginas de uma rodada (por cursor, até o corte fixo). `terminou` falso: parou no teto de páginas. */
async function baixar(buscar: (q: ConsultaCatalogo) => Promise<RespostaCatalogo>, desde: string | undefined, versao: number | undefined): Promise<Baixado> {
  const itens: ItemCampo[] = [];
  const removidos = new Set<string>();
  let primeira: RespostaCatalogo | undefined;
  let ate: string | undefined;
  let apos: string | undefined;
  let terminou = false;
  for (let page = 1; page <= MAX_PAGINAS; page++) {
    const r = await buscar({ desde, page, per_page: POR_PAGINA, sincronizar: true, versao, ate, apos });
    if (!primeira) {
      primeira = r;
      // o servidor tem outra versão do catálogo: veio tudo e o que o aparelho guarda deve ser substituído, não somado
      if (r.reiniciar) desde = undefined;
      ate = r.ate || undefined;
    }
    itens.push(...r.items.map(semCusto));
    for (const id of r.removidos ?? []) removidos.add(id);
    // por cursor (servidor atual): `proximo` vazio é o fim; sem o campo, a paginação por número de página de antes
    if (typeof r.proximo === "string" ? !r.proximo : !r.items.length || page * POR_PAGINA >= r.total) {
      terminou = true;
      break;
    }
    apos = r.proximo || undefined;
  }
  if (!primeira) throw new Error("sem resposta do catálogo");
  return { itens, removidos, primeira, terminou };
}

async function rodada(e: Escopo, buscar: (q: ConsultaCatalogo) => Promise<RespostaCatalogo>): Promise<ResultadoSync> {
  marcarSincronizando(true);
  try {
    const m = await metaCatalogo(e).ler();
    // cache num formato antigo (ESQUEMA_CATALOGO): ignora o ponto de partida e baixa tudo, substituindo o que o aparelho guarda
    const velho = !!m && (m.esquema ?? 1) < ESQUEMA_CATALOGO;
    let desde = velho ? undefined : m?.sincronizado_em;
    let b = await baixar(buscar, desde, velho ? undefined : m?.versao);
    // A permissão da pessoa mudou desde a última rodada (passou a ver tudo ou deixou de ver): o delta não traz o que ela deixou de ver,
    // então o cache velho não vale. Baixa tudo de novo e substitui.
    if (m && desde && b.primeira.visao_completa !== m.visao_completa) b = await baixar(buscar, undefined, undefined);
    const { itens, removidos, primeira, terminou } = b;
    if (primeira.reiniciar || (m && primeira.visao_completa !== m.visao_completa)) desde = undefined;
    marcarOk();
    // o que veio de novo e também saiu: vale a saída só se não voltou na lista
    const vistos = new Set(itens.map((i) => i.id));
    const sai = [...removidos].filter((id) => !vistos.has(id));
    const completo = !desde;
    const ok = await itensLocais(e).aplicar(itens.map((i) => [i.id, i] as [string, ItemCampo]), sai, completo);
    if (itens.length || sai.length || completo) emMemoria.delete(donoDe(e));
    const baixado_em = new Date().toISOString();
    // rodada cortada no teto de páginas: não registra o ponto de partida (um delta a partir dele perderia o resto do catálogo)
    if (ok && terminou) {
      await metaCatalogo(e).gravar({ sincronizado_em: primeira.sincronizado_em, baixado_em, visao_completa: primeira.visao_completa, filtrar_estoque: primeira.filtrar_estoque, versao: primeira.versao, esquema: ESQUEMA_CATALOGO });
      marcarUltimaSync(baixado_em);
    }
    return { itens: itens.length, removidos: sai.length, completo, baixado_em, ...(terminou ? {} : { parcial: true }) };
  } catch (x) {
    if (ehErroDeRede(x)) await falhouUmRecurso();
    throw x;
  } finally {
    marcarSincronizando(false);
  }
}
