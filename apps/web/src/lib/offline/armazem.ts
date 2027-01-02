// Armazém local do Modo vendedor (IndexedDB): uma camada só para tudo o que o campo guarda no aparelho (LX-00a).
//   rascunhos         pedido em andamento (chave «usuário:loja», como no VC-02)
//   catalogo          itens do catálogo da loja (delta do VC-01)
//   clientes          clientes para vender sem sinal (VC-04/VC-08)
//   formas_pagamento  formas e condições (VC-05)
//   fila              envios pendentes, cada um com a sua chave de idempotência
//   meta              o que cada coleção sabe de si (último sincronismo, «quem sou eu» para abrir sem sinal)
// As coleções novas guardam «usuário:loja» no começo da chave. As duas são UUIDs únicos no sistema inteiro, então a empresa
// já está implícita (o `Me` não expõe o tenant_id): trocar de pessoa ou de loja no mesmo aparelho nunca mistura dados.
// Sem IndexedDB (janela privada antiga, bloqueio, cota cheia): NÃO há cópia em memória. As leituras voltam vazias e as gravações devolvem
// `false`; quem enfileira é avisado (`ArmazemIndisponivel`, ROB-90) e o campo mostra o erro em vez de «Na fila». Nada fica só na memória da aba.
import { abaDeSuporte } from "../armazenamento";
import { criarAvisos } from "../store-externo";
import { ArmazemIndisponivel, exigirGravado } from "./armazem-erro.ts";

export { ArmazemIndisponivel, exigirGravado };

const BANCO = "nitrous-campo";

export type NomeLoja = "rascunhos" | "catalogo" | "clientes" | "formas_pagamento" | "fila" | "meta";
const TODAS: NomeLoja[] = ["rascunhos", "catalogo", "clientes", "formas_pagamento", "fila", "meta"];

/** Uma migração por versão do banco (índice 0 = versão 1). Nunca edite uma antiga: acrescente outra no fim. */
const MIGRACOES: Array<(db: IDBDatabase, tx: IDBTransaction) => void> = [
  (db) => void db.createObjectStore("rascunhos"),
  (db) => {
    for (const nome of ["catalogo", "clientes", "formas_pagamento", "fila", "meta"]) db.createObjectStore(nome);
  },
  // O catálogo guardado até aqui podia ter o custo dos itens (quem tem relatorios.custos.ver o recebia). O cache do aparelho não guarda
  // custo: apaga os itens e o «sincronizado_em» de cada dono, e a próxima sincronização baixa tudo de novo, já sem custo.
  (_db, tx) => {
    tx.objectStore("catalogo").clear();
    const m = tx.objectStore("meta");
    m.openCursor().onsuccess = (ev) => {
      const c = (ev.target as IDBRequest<IDBCursorWithValue | null>).result;
      if (!c) return;
      if (String(c.key).endsWith("catalogo")) c.delete();
      c.continue();
    };
  },
];
export const VERSAO_BANCO = MIGRACOES.length;

let aberto: Promise<IDBDatabase | null> | undefined;

// ROB-94: `blocked` não é falha: outra aba (de uma versão antiga do app, sem o gancho `onversionchange`) ainda segura a conexão antiga e o
// `success` chega quando ela soltar. Espera até `ESPERA_BLOQUEIO_MS`; só então «não deu». Uma falha que pode passar (bloqueio, `error`) não
// fica guardada para sempre: a próxima chamada tenta de novo, no máximo uma vez a cada `INTERVALO_TENTATIVA_MS`. A falta de `indexedDB` fica.
const ESPERA_BLOQUEIO_MS = 5000;
const INTERVALO_TENTATIVA_MS = 3000;
let falhouEm = -Infinity;
// ROB-103: o aparelho não tem IndexedDB utilizável (a abertura falhou sem chance de passar). Diferente de `abrir()` devolver `null` por
// bloqueio ou erro passageiro: aí o banco pode existir e guardar dados que a limpeza não viu.
let semIndexedDB = false;

// Saiu da conta e apagou tudo: até o próximo login nada mais é gravado. Um envio que ainda estava no ar quando a pessoa saiu volta
// depois da limpeza e não pode recriar o banco com o rascunho dela (LX-00a, revisão do VC-08).
let apagado = false;
/** Com o aparelho apagado (saiu, ainda não entrou de novo) a fila para: nenhum envio novo começa. */
export const aparelhoApagado = () => apagado;
/** Login ou cadastro: o aparelho volta a guardar dados. */
export const reabrirAparelho = () => {
  apagado = false;
};

function abrir(): Promise<IDBDatabase | null> {
  // CD-17: no acesso de suporte nada fica no aparelho de quem atende, e o banco nem chega a ser criado
  if (apagado || abaDeSuporte()) return Promise.resolve(null);
  if (aberto) return aberto;
  if (Date.now() - falhouEm < INTERVALO_TENTATIVA_MS) return Promise.resolve(null);
  const esta: Promise<IDBDatabase | null> = new Promise((ok) => {
    let terminou = false;
    let espera: ReturnType<typeof setTimeout> | undefined;
    // `passageira`: bloqueio ou erro de abertura (vale tentar de novo); sem ela, o aparelho não tem IndexedDB e o «não deu» fica
    const terminar = (db: IDBDatabase | null, passageira = false) => {
      if (terminou) return;
      terminou = true;
      clearTimeout(espera);
      if (!db && !passageira) semIndexedDB = true;
      if (!db && passageira) {
        if (aberto === esta) aberto = undefined;
        falhouEm = Date.now();
      }
      ok(db);
    };
    try {
      const req = indexedDB.open(BANCO, VERSAO_BANCO);
      req.onupgradeneeded = (e) => {
        for (let v = e.oldVersion; v < MIGRACOES.length; v++) MIGRACOES[v]!(req.result, req.transaction!);
      };
      req.onsuccess = () => {
        const db = req.result;
        // chegou depois de desistirmos (a outra aba soltou o banco): a próxima chamada abre a sua própria conexão, esta não fica solta
        if (terminou) return db.close();
        // outra aba pediu para apagar ou atualizar o banco: solta o nosso para não travá-la
        db.onversionchange = () => {
          db.close();
          if (aberto === esta) aberto = undefined; // não derruba uma abertura nova que já esteja em andamento
        };
        terminar(db);
      };
      req.onerror = () => terminar(null, true);
      req.onblocked = () => {
        espera ??= setTimeout(() => terminar(null, true), ESPERA_BLOQUEIO_MS);
      };
    } catch {
      terminar(null);
    }
  });
  aberto = esta;
  return esta;
}

type Abre = (nome: NomeLoja) => IDBObjectStore;

/** Lê e grava na mesma transação: `f` devolve o valor novo, `null` para apagar ou `undefined` para não mexer. */
function mudarNaLoja<T>(s: IDBObjectStore, chave: string, f: (atual: T | undefined) => T | null | undefined) {
  const req = s.get(chave) as IDBRequest<T | undefined>;
  req.onsuccess = () => {
    const novo = f(req.result);
    if (novo === null) s.delete(chave);
    else if (novo !== undefined) s.put(novo, chave);
  };
}

/** Uma transação com as lojas pedidas. Escrita só termina com a transação confirmada (recarregar logo depois não pode perdê-la). */
async function executar<T>(lojas: NomeLoja[], modo: IDBTransactionMode, f: (loja: Abre) => IDBRequest<T> | void): Promise<{ ok: boolean; valor: T | undefined }> {
  const db = await abrir();
  if (!db) return { ok: false, valor: undefined };
  return new Promise((fim) => {
    try {
      const tx = db.transaction(lojas, modo);
      const req = f((n) => tx.objectStore(n));
      tx.oncomplete = () => fim({ ok: true, valor: req ? req.result : undefined });
      tx.onerror = tx.onabort = () => fim({ ok: false, valor: undefined });
    } catch {
      fim({ ok: false, valor: undefined });
    }
  });
}

const um = async <T>(modo: IDBTransactionMode, f: (s: IDBObjectStore) => IDBRequest<T>) => (await executar<T>(["rascunhos"], modo, (l) => f(l("rascunhos")))).valor;

// Rascunhos (VC-02): a interface de sempre.
export const lerLocal = <T>(chave: string) => um<T>("readonly", (s) => s.get(chave));
/** `false`: o aparelho não guardou (sem IndexedDB, cota cheia, transação abortada). Quem promete «guardado» confere (`exigirGravado`). */
export const gravarLocal = async (chave: string, valor: unknown): Promise<boolean> => (await executar(["rascunhos"], "readwrite", (l) => l("rascunhos").put(valor, chave))).ok;
export const apagarLocal = async (chave: string): Promise<boolean> => (await executar(["rascunhos"], "readwrite", (l) => l("rascunhos").delete(chave))).ok;
/** `colecao.mudar` para os rascunhos: nenhuma outra aba entra entre a leitura e a gravação. */
export const mudarLocal = async <T>(chave: string, f: (atual: T | undefined) => T | null | undefined): Promise<boolean> =>
  (await executar(["rascunhos"], "readwrite", (l) => mudarNaLoja(l("rascunhos"), chave, f))).ok;

/** O aparelho não tem onde guardar (a abertura do banco falhou: sem IndexedDB ou bloqueado)? O campo avisa a pessoa, porque nada do que ela fizer sem sinal fica guardado. */
export async function aparelhoSemArmazem(): Promise<boolean> {
  return !apagado && (await abrir()) === null;
}

/** Todos os valores cujas chaves começam por `prefixo` (rascunhos guardados, VC-06). */
export async function listarLocal<T>(prefixo: string): Promise<T[]> {
  return (await um<T[]>("readonly", (s) => s.getAll(IDBKeyRange.bound(prefixo, prefixo + "￿")))) ?? [];
}

/** Quem é dono dos dados no aparelho. */
export type Escopo = { user_id: string; loja_id: string };
export const escopoDe = (me: { user_id: string; loja_atual: { id: string } }): Escopo => ({ user_id: me.user_id, loja_id: me.loja_atual.id });
const prefixo = (e: Escopo) => `${e.user_id}:${e.loja_id}\u0001`;

export type NomeColecao = Exclude<NomeLoja, "rascunhos">;

/** Uma coleção (objetos por id) de um dono. Sem IndexedDB: lista vazia e gravações que devolvem false. */
export function colecao<T>(nome: NomeColecao, e: Escopo) {
  const pre = prefixo(e);
  const faixa = () => IDBKeyRange.bound(pre, pre + "￿");
  return {
    async listar(): Promise<T[]> {
      return (await executar<T[]>([nome], "readonly", (l) => l(nome).getAll(faixa()))).valor ?? [];
    },
    async contar(): Promise<number> {
      return (await executar<number>([nome], "readonly", (l) => l(nome).count(faixa()))).valor ?? 0;
    },
    async ler(id: string): Promise<T | undefined> {
      return (await executar<T>([nome], "readonly", (l) => l(nome).get(pre + id))).valor;
    },
    async gravar(id: string, valor: T): Promise<boolean> {
      return (await executar([nome], "readwrite", (l) => l(nome).put(valor, pre + id))).ok;
    },
    async apagar(id: string): Promise<boolean> {
      return (await executar([nome], "readwrite", (l) => l(nome).delete(pre + id))).ok;
    },
    /**
     * Lê e grava na MESMA transação, para nenhuma outra aba entrar no meio: `f` recebe o que está guardado agora e devolve o valor novo,
     * `null` para apagar ou `undefined` para não mexer.
     */
    async mudar(id: string, f: (atual: T | undefined) => T | null | undefined): Promise<boolean> {
      return (await executar([nome], "readwrite", (l) => mudarNaLoja(l(nome), pre + id, f))).ok;
    },
    /** O mesmo para vários de uma vez: ou tudo vale, ou nada (recarregar no meio não deixa metade). */
    async mudarTodos(f: (atuais: T[]) => { grava?: Array<[string, T]>; remove?: string[] }): Promise<boolean> {
      return (
        await executar([nome], "readwrite", (l) => {
          const s = l(nome);
          const req = s.getAll(faixa()) as IDBRequest<T[]>;
          req.onsuccess = () => {
            const m = f(req.result);
            for (const [id, v] of m.grava ?? []) s.put(v, pre + id);
            for (const id of m.remove ?? []) s.delete(pre + id);
          };
        })
      ).ok;
    },
    /** Várias mudanças numa transação só (tudo ou nada). `substituir` esvazia antes a coleção do dono. */
    async aplicar(grava: Array<[string, T]>, remove: string[] = [], substituir = false): Promise<boolean> {
      return (
        await executar([nome], "readwrite", (l) => {
          const s = l(nome);
          if (substituir) s.delete(faixa());
          for (const [id, v] of grava) s.put(v, pre + id);
          for (const id of remove) s.delete(pre + id);
        })
      ).ok;
    },
  };
}

/** `meta`: um valor por nome (último sincronismo e afins), por dono. */
export const meta = <T>(nome: string, e: Escopo) => {
  const c = colecao<T>("meta", e);
  return { ler: () => c.ler(nome), gravar: (v: T) => c.gravar(nome, v), apagar: () => c.apagar(nome) };
};

/** Fora do escopo de loja: o que o aparelho sabe antes de saber quem entrou (o último «quem sou eu», para abrir sem sinal). */
export const metaGlobal = <T>(nome: string) => {
  const chave = `global\u0001${nome}`;
  return {
    async ler(): Promise<T | undefined> {
      return (await executar<T>(["meta"], "readonly", (l) => l("meta").get(chave))).valor;
    },
    async gravar(v: T): Promise<boolean> {
      return (await executar(["meta"], "readwrite", (l) => l("meta").put(v, chave))).ok;
    },
  };
};

const avisosApagar = criarAvisos();
/** Avisa quem guarda cópia em memória (carrinho, telas) para soltar o que tem depois do «apagar dados do aparelho». */
export const quandoApagarDados = avisosApagar.assinar;

/**
 * Trabalho que ainda não chegou ao sistema: um rascunho ou pedido em andamento com itens (que não seja o histórico «enviado»). Os itens da
 * fila contam sempre (cada um é um envio pendente). Nunca se apaga sem a pessoa saber (`avisoDeSaida`).
 */
export const ehNaoEnviado = (loja: "rascunhos" | "fila", v: unknown): boolean => {
  if (loja === "fila") return true;
  const r = v as { linhas?: unknown[]; estado?: string } | null;
  return !!r && Array.isArray(r.linhas) && r.linhas.length > 0 && r.estado !== "enviado";
};

/**
 * O que a limpeza de uma sessão que acabou deixa no aparelho: o não enviado e o pedido em andamento que só tem o cliente (CAMPO-02: ele
 * sumia se o app fosse fechado antes de entrar de novo). Este não conta como pedido não enviado no aviso de saída.
 */
export const ficaNoAparelho = (loja: "rascunhos" | "fila", v: unknown): boolean => {
  const r = v as { cliente?: unknown; estado?: string } | null;
  return ehNaoEnviado(loja, v) || (loja === "rascunhos" && !!r?.cliente && r.estado !== "enviado");
};

/** Quantos pedidos (rascunhos, em andamento e «na fila») e cadastros de cliente novo ainda não foram enviados, em todos os donos deste aparelho. */
export async function contarNaoEnviados(): Promise<{ pedidos: number; clientes: number }> {
  const lerTudo = async <T>(nome: "rascunhos" | "fila") => (await executar<T[]>([nome], "readonly", (l) => l(nome).getAll())).valor ?? [];
  const rascunhos = await lerTudo<unknown>("rascunhos");
  const fila = await lerTudo<{ tipo?: string }>("fila");
  return { pedidos: rascunhos.filter((x) => ehNaoEnviado("rascunhos", x)).length, clientes: fila.filter((i) => i.tipo === "cliente").length };
}

/**
 * «Apagar dados do aparelho»: esvazia e remove o banco inteiro (rascunhos, catálogo, clientes, fila, meta) e as miniaturas guardadas
 * pelo service worker. Roda ao sair (a pessoa confirma antes se houver pedido não enviado: `avisoDeSaida`). Com `manterNaoEnviados`
 * (a sessão acabou ou outra pessoa entrou no aparelho) apaga só o que dá para baixar de novo e o «quem sou eu»; o que ainda não foi
 * enviado fica, cada um no escopo do seu dono, e sobe na sessão dele.
 * ROB-103: `completo: false` quando a limpeza não terminou (transação abortada, cota, banco bloqueado por outra aba, erro ao remover):
 * quem sai avisa a pessoa, porque o catálogo, os clientes e o «quem sou eu» podem ter ficado no aparelho. Sem IndexedDB no aparelho
 * não há o que ficar: `true`; já a abertura que só falhou (bloqueio, erro passageiro) não prova que não há banco: `false`, e o «apagar
 * tudo» ainda tenta o `deleteDatabase`, que não precisa de conexão. Nada muda no resto (a ordem, o `apagado`, o aviso de apagar).
 */
export async function apagarDadosDoAparelho(op: { manterNaoEnviados?: boolean } = {}): Promise<{ completo: boolean }> {
  const db = await abrir();
  const jaApagado = apagado;
  // apagar tudo: a partir daqui o aparelho recusa escritas (inclusive as de um envio em andamento) até o próximo login
  if (!op.manterNaoEnviados) apagado = true;
  let completo = true;
  if (op.manterNaoEnviados) {
    if (db) completo = (await executar(TODAS, "readwrite", (l) => {
      for (const n of ["catalogo", "clientes", "formas_pagamento", "meta"] as NomeLoja[]) l(n).clear();
      for (const n of ["rascunhos", "fila"] as const) {
        l(n).openCursor().onsuccess = (ev) => {
          const c = (ev.target as IDBRequest<IDBCursorWithValue | null>).result;
          if (!c) return;
          if (!ficaNoAparelho(n, c.value)) c.delete();
          c.continue();
        };
      }
    })).ok;
    // sem conexão: se o aparelho já foi apagado ou não tem IndexedDB não há o que ficar; se a abertura só falhou (bloqueio, erro), o banco pode
    // ter dados que não conseguimos limpar
    else completo = jaApagado || semIndexedDB;
  } else if (!semIndexedDB) {
    if (db) {
      // `apagado` já é true: `abrir()` devolve null e este esvaziamento não chega a rodar; quem remove de fato é o `deleteDatabase` abaixo
      // (o resultado dele é o que diz se o aparelho ficou limpo)
      await executar(TODAS, "readwrite", (l) => void TODAS.forEach((n) => l(n).clear()));
      db.close();
      aberto = undefined;
    }
    // sem conexão (abertura bloqueada ou com erro) o banco pode existir: o `deleteDatabase` não precisa de conexão e é quem decide.
    // `blocked` (outra aba ainda segura o banco) e `error` não são «apagou»: o banco segue no aparelho
    completo = await new Promise<boolean>((ok) => {
      try {
        const r = indexedDB.deleteDatabase(BANCO);
        r.onsuccess = () => ok(true);
        r.onerror = r.onblocked = () => ok(false);
      } catch {
        ok(false);
      }
    });
  }
  try {
    for (const k of await caches.keys()) if (k.startsWith("nitrous-fotos-")) await caches.delete(k);
  } catch {
    // melhor-esforço: sem Cache Storage: não há miniaturas para apagar
  }
  avisosApagar.avisar();
  return { completo };
}
