// RV-09: o miolo das preferências de tela (sem React e sem a sessão, para testar no Node).
// O valor salvo na conta vale em todos os aparelhos; o armazenamento local é só a primeira pintura e o modo sem rede.
// Tudo é por pessoa: trocar de conta no mesmo navegador não mistura as preferências nem grava na conta errada.
import { criarAvisos } from "./store-externo.ts";

export type TransportePreferencias<P> = {
  ler(): Promise<P>;
  gravar(chave: string, valor: unknown): Promise<unknown>;
  apagar(chave: string): Promise<unknown>;
};

type Armazenamento = Pick<Storage, "getItem" | "setItem">;

export type OpcoesLojaPreferencias<P> = {
  transporte: TransportePreferencias<P>;
  /** A pessoa logada agora (null = ninguém): a gravação pendente de outra pessoa é descartada, nunca vai com a sessão nova. */
  quem: () => string | null;
  armazenamento?: () => Armazenamento | undefined;
  /** Espera antes de gravar no servidor (várias mudanças seguidas viram uma só gravação). */
  ms?: number;
};

const PREFIXO = "nitrous.preferencias-ui.";

export function criarLojaPreferencias<P extends object>(o: OpcoesLojaPreferencias<P>) {
  const ms = o.ms ?? 500;
  const valores = new Map<string, Partial<P>>(); // por pessoa
  const carregadas = new Set<string>(); // já leu do servidor nesta carga do app
  const lendo = new Map<string, Promise<void>>();
  // chaves mudadas na tela desde que a leitura do servidor saiu: a resposta (que pode ser velha) não as desfaz,
  // mesmo que a gravação já tenha ido antes da resposta chegar
  const mexidas = new Map<string, Set<string>>();
  const pendentes = new Map<string, { usuario: string; chave: string; valor: unknown; timer: ReturnType<typeof setTimeout> }>();
  const { assinar, avisar } = criarAvisos();

  const local = () => {
    try {
      return o.armazenamento?.();
    } catch {
      // melhor-esforço: o acesso ao armazenamento do aparelho lançou: segue só com a memória
      return undefined;
    }
  };

  function daPessoa(usuario: string): Partial<P> {
    let v = valores.get(usuario);
    if (!v) {
      v = {};
      try {
        const bruto = local()?.getItem(PREFIXO + usuario);
        const lido: unknown = bruto ? JSON.parse(bruto) : null;
        if (lido && typeof lido === "object" && !Array.isArray(lido)) v = lido as Partial<P>;
      } catch {
        // melhor-esforço: sem armazenamento: só a memória
      }
      valores.set(usuario, v);
    }
    return v;
  }

  function guardar(usuario: string, v: Partial<P>) {
    valores.set(usuario, v);
    try {
      local()?.setItem(PREFIXO + usuario, JSON.stringify(v));
    } catch {
      // melhor-esforço: sem armazenamento: só a memória
    }
    avisar();
  }

  function enviar(id: string) {
    const p = pendentes.get(id);
    if (!p) return;
    clearTimeout(p.timer);
    pendentes.delete(id);
    if (o.quem() !== p.usuario) return; // a sessão mudou de pessoa: não grava na conta de outra
    const req = p.valor === undefined ? o.transporte.apagar(p.chave) : o.transporte.gravar(p.chave, p.valor);
    req.catch(() => {}); // melhor-esforço: preferência de tela; sem rede ela vale neste aparelho e sobe na próxima gravação
  }

  return {
    assinar,

    /** O valor da chave para a pessoa (undefined = o padrão da tela). A referência é estável entre leituras. */
    obter<K extends keyof P>(usuario: string, chave: K): P[K] | undefined {
      return daPessoa(usuario)[chave];
    },

    /** Lê do servidor uma vez por carga do app; o servidor manda, menos nas chaves mudadas na tela enquanto a leitura corria. */
    garantir(usuario: string): Promise<void> {
      if (carregadas.has(usuario)) return Promise.resolve();
      const emCurso = lendo.get(usuario);
      if (emCurso) return emCurso;
      const mudadas = new Set<string>();
      for (const pend of pendentes.values()) if (pend.usuario === usuario) mudadas.add(pend.chave);
      mexidas.set(usuario, mudadas);
      const p = o.transporte
        .ler()
        .then((servidor) => {
          carregadas.add(usuario);
          const atual = daPessoa(usuario);
          const novo: Partial<P> = {};
          for (const [k, v] of Object.entries(servidor as object)) if (k !== "$schema") (novo as Record<string, unknown>)[k] = v;
          for (const k of mudadas) {
            const v = (atual as Record<string, unknown>)[k];
            if (v === undefined) delete (novo as Record<string, unknown>)[k];
            else (novo as Record<string, unknown>)[k] = v;
          }
          guardar(usuario, novo);
        })
        .catch(() => {}) // melhor-esforço: preferência de tela; sem rede vale o que o aparelho guardou e a leitura se repete na próxima montagem
        .finally(() => {
          lendo.delete(usuario);
          mexidas.delete(usuario);
        });
      lendo.set(usuario, p);
      return p;
    },

    /** Troca o valor (undefined = volta ao padrão) na hora, na tela, e grava no servidor depois de `ms`. */
    definir<K extends keyof P>(usuario: string, chave: K, valor: P[K] | undefined) {
      const atual = { ...daPessoa(usuario) };
      if (valor === undefined) delete atual[chave];
      else atual[chave] = valor;
      guardar(usuario, atual);
      mexidas.get(usuario)?.add(String(chave));
      const id = usuario + "\n" + String(chave);
      const antes = pendentes.get(id);
      if (antes) clearTimeout(antes.timer);
      pendentes.set(id, { usuario, chave: String(chave), valor, timer: setTimeout(() => enviar(id), ms) });
    },

    /** Grava já o que está pendente (ao esconder a aba ou fechar a página). */
    descarregar() {
      for (const id of [...pendentes.keys()]) enviar(id);
    },
  };
}
