import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import type { ComponentType } from "react";
import { digits, formatDoc } from "../../lib/format";
import { enderecoPrincipal, telefoneDe } from "../../lib/pessoa";
import { ehErroDeRede } from "../../lib/offline/rede";
import { api } from "../../lib/session";
import { hojeISO } from "../../lib/datas.ts";
import { gravarJson, lerJson } from "../../lib/armazenamento";

/** Cliente como o pedido em campo o enxerga. `provisorio` é do cadastro feito sem sinal (VC-08): o id ainda não existe no servidor. */
export type ClienteCampo = {
  id: string;
  nome: string;
  razaoSocial?: string;
  documento?: string;
  documentoFormatado?: string;
  cidade?: string;
  uf?: string;
  telefone?: string;
  situacao?: string;
  provisorio?: boolean;
};

export const deResumo = (p: Schemas["PessoaResumo"]): ClienteCampo => ({
  id: p.id,
  nome: p.nome,
  razaoSocial: p.razao_social || undefined,
  documento: p.documento || undefined,
  documentoFormatado: p.documento_formatado || undefined,
  cidade: p.cidade || undefined,
  uf: p.uf || undefined,
  telefone: telefoneDe(p) || undefined,
  situacao: p.situacao,
});

export const dePessoa = (p: Schemas["Pessoa"]): ClienteCampo => ({
  id: p.id,
  nome: p.nome,
  razaoSocial: p.razao_social || undefined,
  documento: p.documento || undefined,
  documentoFormatado: p.documento_formatado || undefined,
  // o campo vazio do principal cai no do primeiro endereço, como antes do DUP-193
  cidade: enderecoPrincipal(p.enderecos)?.cidade || p.enderecos?.[0]?.cidade || undefined,
  uf: enderecoPrincipal(p.enderecos)?.uf || p.enderecos?.[0]?.uf || undefined,
  telefone: telefoneDe(p) || undefined,
});

/**
 * Costura para o cadastro de cliente novo. O padrão (`CadastroRapidoCliente`) grava na hora pelo passo a passo do E-01.
 * O VC-08 troca por uma versão que guarda o cadastro na fila e devolve um `ClienteCampo` com `provisorio: true`
 * e id temporário; quem chama (`EscolherCliente`) não muda.
 */
export type CadastroCliente = ComponentType<{ aoCadastrar: (c: ClienteCampo) => void; aoFechar: () => void }>;

/** Nome, CNPJ ou telefone: quem digita só números e pontuação (CNPJ, telefone com máscara) busca pelos dígitos, que é o que a busca indexa. */
export function termoBusca(q: string): string {
  const t = q.trim();
  if (/^[\d\s().\-/+]+$/.test(t) && digits(t).length >= 3) return digits(t);
  return t;
}

export const POR_PAGINA = 20;

/** Clientes mais recentes do aparelho: ficam no próprio aparelho (funciona sem sinal) e separados por vendedor. */
const CHAVE_RECENTES = (funcionarioId: string) => `nitrous:campo:clientes-recentes:${funcionarioId}`;
const MAX_RECENTES = 6;

export function lerRecentes(funcionarioId: string | undefined): ClienteCampo[] {
  if (!funcionarioId) return [];
  return lerJson<ClienteCampo[]>("local", CHAVE_RECENTES(funcionarioId), [], Array.isArray)
    .filter((c) => c && typeof c.id === "string" && typeof c.nome === "string")
    .slice(0, MAX_RECENTES);
}

export function lembrarRecente(funcionarioId: string | undefined, c: ClienteCampo) {
  if (!funcionarioId || c.provisorio) return; // o cadastro feito sem sinal ainda não tem id de verdade: não vira «recente»
  // a situação financeira muda: não vai para o aparelho, a folha sempre consulta de novo
  const { situacao: _s, ...guardado } = c;
  const lista = [guardado, ...lerRecentes(funcionarioId).filter((x) => x.id !== c.id)].slice(0, MAX_RECENTES);
  gravarJson("local", CHAVE_RECENTES(funcionarioId), lista); // sem armazenamento: só não lembra
}

/** Data de hoje (AAAA-MM-DD) em Brasília (o helper de lib/datas). */
export { hojeISO };

export type PedidosHoje = Record<string, { n: number; total: number }>;

/** Pedidos (orçamentos e vendas) de hoje por cliente: o aviso «já tem pedido hoje» antes de montar tudo. Reaproveita as listas de orçamentos e vendas com `de=ate=hoje`. */
export function usePedidosHoje(ativo: boolean) {
  const hoje = hojeISO();
  return useQuery({
    queryKey: ["campo", "pedidos-hoje", hoje],
    enabled: ativo,
    staleTime: 30_000,
    queryFn: async (): Promise<PedidosHoje> => {
      const query = { de: hoje, ate: hoje, per_page: 500 };
      const [o, v] = await Promise.all([api.call(api.client.GET("/orcamentos", { params: { query } })), api.call(api.client.GET("/vendas", { params: { query } }))]);
      const out: PedidosHoje = {};
      for (const p of [...o.items, ...v.items]) {
        if (!p.cliente_id) continue;
        const x = (out[p.cliente_id] ??= { n: 0, total: 0 });
        x.n += 1;
        x.total += Number(p.total) || 0;
      }
      return out;
    },
  });
}

/**
 * Os pedidos de hoje não vieram com sinal (TD-ERRO-LISTAS-e): sem isto o aviso «já tem pedido hoje» sumia calado. Sem rede segue como
 * hoje (a consulta nem roda e o aviso não aparece: o aparelho não guarda esta lista).
 */
export const pedidosHojeFalharam = (q: { isError: boolean; data: unknown; error: unknown }) => q.isError && q.data === undefined && !ehErroDeRede(q.error);

export const rotuloPedidosHoje = (n: number) => (n === 1 ? "1 pedido hoje" : `${n} pedidos hoje`);

export const docDe = (c: ClienteCampo) => c.documentoFormatado || formatDoc(c.documento) || "";

/** Quanto ainda cabe no limite de crédito; `null` = sem limite definido. */
export function creditoDisponivel(limite: string | undefined, emUso: string | undefined): number | null {
  const l = Number(limite);
  if (!limite || !Number.isFinite(l) || l <= 0) return null;
  return l - (Number(emUso) || 0);
}
