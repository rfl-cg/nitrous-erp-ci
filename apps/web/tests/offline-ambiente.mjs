// TEST-89: o chão comum dos testes de unidade do Modo vendedor sem sinal (`offline-fila.test.mjs`, `offline-armazem.test.mjs`).
// Não é um teste (não termina em `.test.mjs`): só importado por eles.
//  1. `carregar(caminho)`: importa um módulo de `src/` que usa imports sem extensão (`"../session"`), como o Vite aceita e o Node não;
//     um gancho de resolução tenta `.ts`, `.tsx` e `/index.ts`. O código de produção fica como está. O 2º argumento pede uma cópia nova do módulo.
//  2. `instalarIndexedDB()`: um IndexedDB mínimo na memória (o Node não tem). Cobre só o que `lib/offline/armazem.ts` usa:
//     `open` com migrações, `transaction`, `put/get/getAll/count/delete/clear/openCursor`, `IDBKeyRange.bound` e `deleteDatabase`.
//     Sem dependência nova (nada de `fake-indexeddb`).
import { register } from "node:module";
import { fileURLToPath, pathToFileURL } from "node:url";
import { resolve as caminho } from "node:path";

let gancho = false;
export async function carregar(relativoAoSrc, instancia = "") {
  if (!gancho) {
    gancho = true;
    register(
      "data:text/javascript," +
        encodeURIComponent(`export async function resolve(spec, ctx, next) {
  try { return await next(spec, ctx); } catch (e) {
    if (e.code === "ERR_MODULE_NOT_FOUND" && spec.startsWith(".")) {
      for (const suf of [".ts", ".tsx", "/index.ts"]) { try { return await next(spec + suf, ctx); } catch {} }
    }
    throw e;
  }
}`),
      import.meta.url,
    );
  }
  const src = resolveSrc();
  // `instancia` dá outra cópia do módulo (estado de módulo zerado), como um aparelho recém-aberto
  return import(pathToFileURL(caminho(src, relativoAoSrc)).href + (instancia ? `?${instancia}` : ""));
}
const resolveSrc = () => caminho(fileURLToPath(new URL("../src", import.meta.url)));

/** ROB-90: `cota.cheia = true` faz todo `put` abortar a transação, como um aparelho sem espaço (o teste volta para `false` no fim). */
export const cota = { cheia: false };

/**
 * ROB-94: `ms` (número) faz o próximo `open` ficar «bloqueado por outra aba»: dispara `onblocked` e só entrega o `onsuccess` `ms` depois
 * (a outra aba soltou o banco). `null` = sem bloqueio. O teste volta para `null` no fim. `aberturas` conta os `open` (para ver se tentou de novo).
 */
export const bloqueio = { ms: null, aberturas: 0 };

/**
 * ROB-103: falhas da limpeza do aparelho. `limpar = true` faz todo `clear` abortar a transação (cota, aborto do navegador);
 * `apagarBanco = "bloqueado"` faz o `deleteDatabase` disparar `onblocked` (outra aba segura o banco) e `"erro"`, `onerror`. O teste volta ao padrão no fim.
 */
export const falha = { limpar: false, apagarBanco: null };

const clone = (v) => (v === undefined ? undefined : structuredClone(v));
const noIntervalo = (k, r) => !r || (k >= r.lo && k <= r.hi);
const ehIntervalo = (k) => typeof k === "object" && k !== null && "lo" in k;

class Pedido {
  result = undefined;
  onsuccess = null;
  onerror = null;
}

class Loja {
  dados = new Map();
}

class Transacao {
  pendentes = 0;
  fim = false;
  oncomplete = null;
  onerror = null;
  onabort = null;
  constructor(banco, nomes) {
    this.banco = banco;
    this.nomes = nomes;
    this.#conferirFim();
  }
  #conferirFim() {
    setTimeout(() => {
      if (this.pendentes === 0 && !this.fim) {
        this.fim = true;
        this.oncomplete?.({ target: this });
      }
    }, 0);
  }
  /** Agenda `f` (a operação em si) como um pedido; a transação termina quando não sobrar pedido nenhum. */
  pedir(f) {
    const req = new Pedido();
    this.pendentes++;
    setTimeout(() => {
      if (!this.fim) f(req);
      this.pendentes--;
      if (this.pendentes === 0) this.#conferirFim();
    }, 0);
    return req;
  }
  /** ROB-90: a transação aborta (cota cheia, `QuotaExceededError`): nada do que ela fez vale e o `onabort` toca. */
  abortar() {
    if (this.fim) return;
    this.fim = true;
    this.onabort?.({ target: this });
  }
  objectStore(nome) {
    if (!this.nomes.includes(nome)) throw new Error(`loja fora da transação: ${nome}`);
    const loja = this.banco.lojas.get(nome);
    const chaves = (r) => [...loja.dados.keys()].filter((k) => noIntervalo(k, r)).sort();
    const entregar = (req, valor) => {
      req.result = valor;
      req.onsuccess?.({ target: req });
    };
    return {
      put: (valor, chave) =>
        this.pedir((req) => {
          if (cota.cheia) return this.abortar(); // ROB-90: cota estourada: o `put` aborta a transação inteira
          loja.dados.set(chave, clone(valor));
          entregar(req, chave);
        }),
      get: (chave) => this.pedir((req) => entregar(req, clone(loja.dados.get(chave)))),
      getAll: (r) => this.pedir((req) => entregar(req, chaves(r).map((k) => clone(loja.dados.get(k))))),
      count: (r) => this.pedir((req) => entregar(req, chaves(r).length)),
      delete: (chave) =>
        this.pedir((req) => {
          for (const k of ehIntervalo(chave) ? chaves(chave) : [chave]) loja.dados.delete(k);
          entregar(req, undefined);
        }),
      clear: () =>
        this.pedir((req) => {
          if (falha.limpar) return this.abortar(); // ROB-103: a limpeza aborta a transação inteira
          loja.dados.clear();
          entregar(req, undefined);
        }),
      openCursor: () => {
        const todas = chaves();
        let i = 0;
        const req = new Pedido();
        const passo = () => {
          this.pendentes++;
          setTimeout(() => {
            const k = todas[i++];
            req.result =
              k === undefined
                ? null
                : { key: k, value: clone(loja.dados.get(k)), delete: () => loja.dados.delete(k), continue: passo };
            req.onsuccess?.({ target: req });
            this.pendentes--;
            if (this.pendentes === 0) this.#conferirFim();
          }, 0);
        };
        passo();
        return req;
      },
    };
  }
}

class Banco {
  versao = 0;
  lojas = new Map();
  fechado = false;
  onversionchange = null;
  createObjectStore(nome) {
    this.lojas.set(nome, new Loja());
  }
  transaction(nomes) {
    if (this.fechado) throw new Error("banco fechado");
    return new Transacao(this, nomes);
  }
  close() {
    this.fechado = true;
  }
}

/**
 * Instala `indexedDB` e `IDBKeyRange` no `globalThis`. Devolve `{ bancos, desinstalar }`: `bancos` é o mapa nome → banco (para o
 * teste conferir o que ficou e o que foi apagado), `desinstalar` volta ao Node puro (sem IndexedDB).
 */
export function instalarIndexedDB() {
  const bancos = new Map();
  const anterior = ["indexedDB", "IDBKeyRange"].map((n) => [n, Object.getOwnPropertyDescriptor(globalThis, n)]);
  const definir = (n, valor) => Object.defineProperty(globalThis, n, { configurable: true, writable: true, value: valor });
  definir("IDBKeyRange", { bound: (lo, hi) => ({ lo, hi }) });
  definir("indexedDB", {
    open(nome, versao) {
      const req = new Pedido();
      req.transaction = null;
      req.onblocked = null;
      bloqueio.aberturas++;
      const abrir = () => {
        let banco = bancos.get(nome);
        const velha = banco?.versao ?? 0;
        if (!banco || banco.fechado) {
          banco ??= new Banco();
          banco.fechado = false;
          bancos.set(nome, banco);
        }
        req.result = banco;
        if (velha < versao) {
          banco.versao = versao;
          req.transaction = new Transacao(banco, ["rascunhos", "catalogo", "clientes", "formas_pagamento", "fila", "meta"]);
          req.onupgradeneeded?.({ oldVersion: velha, target: req });
        }
        req.onsuccess?.({ target: req });
      };
      const espera = bloqueio.ms;
      setTimeout(() => {
        if (espera === null) return abrir();
        req.onblocked?.({ target: req }); // outra aba segura a conexão antiga: o `success` só vem quando ela soltar
        setTimeout(abrir, espera);
      }, 0);
      return req;
    },
    deleteDatabase(nome) {
      const req = new Pedido();
      req.onblocked = null;
      setTimeout(() => {
        if (falha.apagarBanco === "bloqueado") return req.onblocked?.({ target: req }); // ROB-103: o banco fica; o `success` só viria quando a outra aba soltasse
        if (falha.apagarBanco === "erro") return req.onerror?.({ target: req });
        bancos.delete(nome);
        req.onsuccess?.({ target: req });
      }, 0);
      return req;
    },
  });
  return {
    bancos,
    desinstalar() {
      for (const [n, d] of anterior) {
        if (d) Object.defineProperty(globalThis, n, d);
        else delete globalThis[n];
      }
    },
  };
}
