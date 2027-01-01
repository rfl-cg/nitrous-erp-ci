// Clientes no aparelho (VC-08): a carteira do vendedor (ou todos, se ele não tem carteira) baixada de `GET /campo/clientes`, no mesmo
// desenho do catálogo (primeira vez tudo, depois só o delta com os `removidos`). Sem sinal, a escolha de cliente do pedido lê daqui.
// Só o necessário para escolher (nome, documento, bairro, telefone): crédito e situação financeira mudam toda hora e não vão para o aparelho.
import type { Schemas } from "@nitrous/api-client";
import { colecao, meta, type Escopo } from "./armazem";
import { ehErroDeRede, falhouUmRecurso, marcarOk } from "./rede";

export type ClienteLocal = Schemas["CampoCliente"];
export type RespostaClientes = Schemas["ClientesCampo"];
/** Mesmo protocolo do catálogo (VC-01): `ate` e `apos` andam por cursor até um corte fixo. */
export type ConsultaClientes = { vendedor_id?: string; desde?: string; per_page?: number; apos?: string; ate?: string };

export type MetaClientes = {
  sincronizado_em: string;
  baixado_em: string;
  /** Com `carteira`, só os clientes do vendedor; sem carteira ele não tem ninguém e o aparelho guarda todos. */
  escopo: "carteira" | "todos";
};

const POR_PAGINA = 500;
const MAX_PAGINAS = 100;

export const clientesLocais = (e: Escopo) => colecao<ClienteLocal>("clientes", e);
export const metaClientes = (e: Escopo) => meta<MetaClientes>("clientes", e);

const emCurso = new Map<string, Promise<number>>();

/** Uma rodada (chamadas simultâneas do mesmo dono dividem a mesma). Devolve quantos clientes vieram. `funcionarioId` = a carteira da pessoa; sem ele guarda todos. `buscar` é o servidor (`sincronizarClientesDoServidor`, em `buscas-api.ts`, ou o falso do teste). */
export function sincronizarClientes(e: Escopo, funcionarioId: string | undefined, buscar: (q: ConsultaClientes) => Promise<RespostaClientes>): Promise<number> {
  const dono = `${e.user_id}:${e.loja_id}`;
  let p = emCurso.get(dono);
  if (!p) {
    p = rodada(e, funcionarioId, buscar).finally(() => emCurso.delete(dono));
    emCurso.set(dono, p);
  }
  return p;
}

/** Todas as páginas de uma rodada. `terminou` falso: parou no teto de páginas (o «sincronizado_em» não deve ser guardado). */
async function baixar(buscar: (q: ConsultaClientes) => Promise<RespostaClientes>, base: ConsultaClientes) {
  const itens: ClienteLocal[] = [];
  const removidos = new Set<string>();
  let primeira: RespostaClientes | undefined;
  let ate: string | undefined;
  let apos: string | undefined;
  let terminou = false;
  for (let pagina = 1; pagina <= MAX_PAGINAS; pagina++) {
    const r = await buscar({ ...base, per_page: POR_PAGINA, ate, apos });
    if (!primeira) {
      primeira = r;
      ate = r.ate || undefined;
    }
    itens.push(...r.items);
    for (const id of r.removidos ?? []) removidos.add(id);
    if (!r.proximo) {
      terminou = true;
      break;
    }
    apos = r.proximo;
  }
  return { itens, removidos, primeira: primeira!, terminou };
}

async function rodada(e: Escopo, funcionarioId: string | undefined, buscar: (q: ConsultaClientes) => Promise<RespostaClientes>): Promise<number> {
  try {
    const m = await metaClientes(e).ler();
    // o delta continua no escopo da primeira rodada; se o vendedor ganhou ou perdeu a carteira (funcionário ligado ou não), recomeça
    let escopo: MetaClientes["escopo"] = m?.escopo ?? (funcionarioId ? "carteira" : "todos");
    if (escopo === "carteira" && !funcionarioId) escopo = "todos";
    const mesmo = !!m && m.escopo === escopo;
    const desde = mesmo ? m!.sincronizado_em : undefined;
    let r = await baixar(buscar, { desde, ...(escopo === "carteira" ? { vendedor_id: funcionarioId } : {}) });
    // primeira vez e a carteira está vazia: guarda todos os clientes ativos (a escolha offline precisa de alguém)
    if (!desde && escopo === "carteira" && r.primeira.total === 0) {
      escopo = "todos";
      r = await baixar(buscar, {});
    }
    marcarOk();
    const vistos = new Set(r.itens.map((c) => c.id));
    const sai = [...r.removidos].filter((id) => !vistos.has(id));
    const ok = await clientesLocais(e).aplicar(r.itens.map((c) => [c.id, c] as [string, ClienteLocal]), sai, !desde);
    // rodada cortada no teto de páginas: não registra o ponto de partida (um delta a partir dele perderia o resto)
    if (ok && r.terminou) await metaClientes(e).gravar({ sincronizado_em: r.primeira.sincronizado_em, baixado_em: new Date().toISOString(), escopo });
    return r.itens.length;
  } catch (x) {
    if (ehErroDeRede(x)) await falhouUmRecurso();
    throw x;
  }
}
