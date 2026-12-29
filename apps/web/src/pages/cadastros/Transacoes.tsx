// Aba «Transações»/«Operações» da ficha (ref. 01-cadastros): um tipo por vez, com busca, período e loja. Cada tipo usa a lista que já
// existe na API, filtrada pelo cadastro, e só aparece para quem tem a permissão dela; o escopo de loja e de registro é o da própria lista.
import { useNavigate } from "@tanstack/react-router";
import { Receipt } from "@phosphor-icons/react";
import { useState } from "react";
import { useDebouncedValor } from "../../lib/debounce";
import { brl, dataBR } from "../../lib/format";
import { api, useCan, useMe } from "../../lib/session";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { LinkLinha } from "../../ui/LinkLinha";
import { CarregarMais, ContagemLista, TabelaResponsiva } from "../../ui/ListaCartoes";
import { Selo, seloNota } from "../../ui/SeloNota";
import { Empty, Spinner } from "../../ui/ui";
import { dataBRd, PeriodoPicker, type Periodo } from "../estoque/comum";
import { STATUS } from "../financeiro/comum";
import { SITUACAO_COMPRA } from "../fiscal/comum";
import { STATUS_NFSE } from "../fiscal/nfse/comum";
import type { TipoPessoaRota } from "./comum";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";

type Linha = { id: string; href: string; titulo: string; detalhe?: string; data: string; selo: { nome: string; cor: string }; valor: string; /** permissão que a tela de `href` pede além da do tipo; sem ela, `alternativa` (ou o texto sem link) */ abre?: string; alternativa?: string };
type Filtro = { id: string; q?: string; de?: string; ate?: string; loja_id?: string; page: number; per_page: number };
type Resposta = { total: number; page: number; items: Linha[] };
type Tipo = { id: string; rotulo: string; perm: string; vazio: string; buscar: (f: Filtro) => Promise<Resposta> };

const mapear = <T,>(r: { total: number; page: number; items: T[] | null }, linha: (x: T) => Linha): Resposta => ({ total: r.total, page: r.page, items: (r.items ?? []).map(linha) });

type CampoPessoa = "cliente_id" | "transportadora_id";

const pedidos = (etapa: "venda" | "orcamento", campo: CampoPessoa): Tipo => {
  const venda = etapa === "venda";
  return {
    id: venda ? "vendas" : "orcamentos",
    rotulo: venda ? "Vendas" : "Orçamentos",
    perm: venda ? "vendas.vendas.ver" : "vendas.orcamentos.ver",
    vazio: venda ? "Nenhuma venda" : "Nenhum orçamento",
    buscar: async ({ id, ...f }) => {
      const query = { ...f, [campo]: id };
      const r = await api.call(venda ? api.client.GET("/vendas", { params: { query } }) : api.client.GET("/orcamentos", { params: { query } }));
      return mapear(r, (x) => ({
        id: x.id, href: `${venda ? "/vendas" : "/orcamentos"}/${x.id}`, titulo: `${venda ? "Venda" : "Orçamento"} nº ${x.numero}`,
        detalhe: campo === "transportadora_id" ? x.cliente_nome : undefined, data: dataBRd(x.data), selo: x.situacao, valor: x.total,
      }));
    },
  };
};

const compras = (servico: boolean, campo: "fornecedor_id" | "transportadora_id"): Tipo => ({
  id: servico ? "compras-servicos" : "compras",
  rotulo: servico ? "Compras de serviços" : "Compras de produtos",
  perm: "estoque.compras.ver",
  vazio: "Nenhuma compra",
  buscar: async ({ id, ...f }) => {
    const query = { ...f, [campo]: id };
    const r = await api.call(servico ? api.client.GET("/compras-servicos", { params: { query } }) : api.client.GET("/compras-produtos", { params: { query } }));
    return mapear(r, (x) => ({
      id: x.id, href: `/estoque/${servico ? "compras-servicos" : "compras-produtos"}/${x.id}/editar`, titulo: `Compra nº ${x.numero}`,
      detalhe: campo === "transportadora_id" ? x.fornecedor_nome : x.nfe_numero ? `NF-e ${x.nfe_numero}` : undefined, data: dataBRd(x.data_emissao), selo: x.situacao, valor: x.total,
    }));
  },
});

const contas = (tipo: "pagar" | "receber"): Tipo => ({
  id: tipo === "pagar" ? "pagamentos" : "recebimentos",
  rotulo: tipo === "pagar" ? "Pagamentos" : "Recebimentos",
  perm: `financeiro.${tipo}.ver`,
  vazio: tipo === "pagar" ? "Nenhum pagamento" : "Nenhum recebimento",
  buscar: async ({ id, ...f }) => {
    const query = { ...f, pessoa_id: id, order: "desc" as const };
    const r = await api.call(tipo === "pagar" ? api.client.GET("/financeiro/contas-a-pagar", { params: { query } }) : api.client.GET("/financeiro/contas-a-receber", { params: { query } }));
    return mapear(r, (x) => ({
      id: x.id, href: `/financeiro/contas-a-${tipo}/${x.id}`, titulo: x.descricao || `Lançamento nº ${x.numero}`,
      detalhe: `Nº ${x.numero}${x.parcelas > 1 ? ` · parcela ${x.parcela} de ${x.parcelas}` : ""}`, data: dataBRd(x.vencimento),
      selo: { nome: STATUS[x.status]?.rotulo ?? x.status, cor: STATUS[x.status]?.cor ?? "cinza" }, valor: x.valor,
    }));
  },
});

const devolucoes: Tipo = {
  id: "devolucoes",
  rotulo: "Trocas e devoluções",
  perm: "vendas.devolucoes.ver",
  vazio: "Nenhuma troca ou devolução",
  buscar: async ({ id, ...f }) => {
    const r = await api.call(api.client.GET("/devolucoes", { params: { query: { ...f, per_page: Math.min(f.per_page, 200), cliente_id: id } } }));
    return mapear(r, (x) => ({
      id: x.id, href: `/vendas/${x.pedido_id}`, abre: "vendas.vendas.ver", titulo: `${x.tipo === "troca" ? "Troca" : "Devolução"} nº ${x.codigo}`, detalhe: `Venda nº ${x.pedido_numero}`,
      data: dataBR(x.devolvido_em), selo: { nome: "Concluída", cor: "verde" }, valor: x.valor,
    }));
  },
};

const notasFiscais = (modelo: 55 | 65): Tipo => ({
  id: modelo === 55 ? "nfe" : "nfce",
  rotulo: modelo === 55 ? "Notas de produtos (NF-e)" : "Notas do consumidor (NFC-e)",
  perm: "fiscal.notas.ver",
  vazio: modelo === 55 ? "Nenhuma NF-e" : "Nenhuma NFC-e",
  buscar: async ({ id, ...f }) => {
    const query = { ...f, cliente_id: id };
    const r = await api.call(modelo === 55 ? api.client.GET("/fiscal/nfe", { params: { query } }) : api.client.GET("/fiscal/nfce", { params: { query } }));
    return mapear(r, (x) => ({
      id: x.id, href: `/fiscal/${modelo === 55 ? "nfe" : "nfce"}/${x.id}`, titulo: `${modelo === 55 ? "NF-e" : "NFC-e"} nº ${x.numero}`, detalhe: x.natureza_nome,
      data: dataBR(x.emissao), selo: seloNota(x), valor: x.total,
    }));
  },
});

const notasServico: Tipo = {
  id: "nfse",
  rotulo: "Notas de serviços (NFS-e)",
  perm: "fiscal.nfse.ver",
  vazio: "Nenhuma NFS-e",
  buscar: async ({ id, ...f }) => {
    const r = await api.call(api.client.GET("/fiscal/nfse", { params: { query: { ...f, cliente_id: id } } }));
    return mapear(r, (x) => ({
      id: x.id, href: `/fiscal/nfse/${x.id}`, titulo: x.numero_nfse ? `NFS-e nº ${x.numero_nfse}` : `DPS nº ${x.numero}`, detalhe: x.natureza_nome,
      data: dataBR(x.emissao), selo: STATUS_NFSE[x.status] ?? { nome: x.status, cor: "cinza" }, valor: x.valor,
    }));
  },
};

const notasCompras: Tipo = {
  id: "notas-compras",
  rotulo: "Notas de compras",
  perm: "fiscal.compras.ver",
  vazio: "Nenhuma nota de compra",
  buscar: async ({ id, ...f }) => {
    const r = await api.call(api.client.GET("/fiscal/notas-compras", { params: { query: { ...f, fornecedor_id: id } } }));
    return mapear(r, (x) => ({
      // sem tela própria: a nota que já virou compra abre a compra; as outras, a lista de notas
      id: x.id, href: x.compra_id ? `/estoque/compras-produtos/${x.compra_id}/editar` : "/fiscal/notas-compras",
      abre: x.compra_id ? "estoque.compras.ver" : undefined, alternativa: "/fiscal/notas-compras",
      titulo: `${x.tipo === "nfse" ? "NFS-e" : "NF-e"} nº ${x.numero}`, detalhe: x.compra_numero ? `Compra nº ${x.compra_numero}` : undefined,
      data: dataBRd(x.emissao), selo: SITUACAO_COMPRA[x.situacao] ?? { nome: x.situacao, cor: "cinza" }, valor: x.valor_total,
    }));
  },
};

const TIPOS: Record<TipoPessoaRota, Tipo[]> = {
  clientes: [pedidos("venda", "cliente_id"), pedidos("orcamento", "cliente_id"), contas("receber"), devolucoes, notasFiscais(55), notasFiscais(65), notasServico],
  fornecedores: [compras(false, "fornecedor_id"), compras(true, "fornecedor_id"), contas("pagar"), notasCompras],
  transportadoras: [pedidos("venda", "transportadora_id"), pedidos("orcamento", "transportadora_id"), compras(false, "transportadora_id"), compras(true, "transportadora_id"), contas("pagar")],
};

const TUDO: Periodo = { de: "", ate: "", rotulo: "Todo o período" };

export default function Transacoes({ rota, id }: { rota: TipoPessoaRota; id: string }) {
  const can = useCan();
  const nav = useNavigate();
  const { data: me } = useMe();
  const tipos = TIPOS[rota].filter((t) => can(t.perm));
  const [escolhido, setEscolhido] = useState("");
  const tipo = tipos.find((t) => t.id === escolhido) ?? tipos[0];
  const [q, setQ] = useState("");
  const dq = useDebouncedValor(q, 250);
  const [periodo, setPeriodo] = useState<Periodo>(TUDO);
  const [loja, setLoja] = useState("");
  const lojas = me?.lojas ?? [];
  const lista = useListaPaginada(["transacoes", rota, id, tipo?.id, dq, periodo.de, periodo.ate, loja],
    (page, per_page) => tipo!.buscar({ id, q: dq || undefined, de: periodo.de || undefined, ate: periodo.ate || undefined, loja_id: loja || undefined, page, per_page }),
    { enabled: !!tipo, manterAnterior: false });

  if (!tipo)
    return <Empty icon={<Receipt className="ic" style={{ width: 26, height: 26 }} />} title="Sem acesso às transações" text="O seu grupo de acesso não permite vendas, compras, financeiro nem notas." />;

  const itens = lista.data?.items ?? [];
  const estado = estadoDaLista(lista, itens.length === 0);
  const filtrado = !!dq || !!periodo.de;
  return (
    <div data-testid="transacoes">
      <div className="toolbar">
        <select className="mini chip-select" value={tipo.id} onChange={(e) => setEscolhido(e.target.value)} aria-label={rota === "transportadoras" ? "Tipo de operação" : "Tipo de transação"} data-testid="transacoes-tipo">
          {tipos.map((t) => (
            <option key={t.id} value={t.id}>
              {t.rotulo}
            </option>
          ))}
        </select>
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar nas transações" data-testid="transacoes-busca" placeholder="Número ou descrição"
          sugestoes={{
            buscar: async (t) => (await tipo.buscar({ id, q: t, de: periodo.de || undefined, ate: periodo.ate || undefined, loja_id: loja || undefined, page: 1, per_page: MAX_SUGESTOES })).items ?? [],
            linha: (x) => ({ titulo: x.titulo, detalhe: [x.detalhe, x.data, x.selo.nome].filter(Boolean).join(" · "), colunas: [{ titulo: "Valor", valor: brl(x.valor) }] }),
            abrir: (x) => {
              const href = !x.abre || can(x.abre) ? x.href : x.alternativa;
              if (href) void nav({ to: href });
            },
          }}
        />
        {lojas.length > 1 && (
          <select className="mini chip-select" value={loja || me!.loja_atual.id} onChange={(e) => setLoja(e.target.value)} aria-label="Loja">
            {lojas.map((l) => (
              <option key={l.id} value={l.id}>
                {l.nome}
              </option>
            ))}
          </select>
        )}
        <PeriodoPicker valor={periodo} onChange={setPeriodo} />
        <ContagemLista lista={lista} />
      </div>
      <AvisoAtualizar q={lista} />
      {estado === "carregando" && <Spinner />}
      {estado === "erro" && <ErroCarregar q={lista} oque="as transações" />}
      {estado === "vazio" && (
        <Empty
          icon={<Receipt className="ic" style={{ width: 26, height: 26 }} />}
          title={`${tipo.vazio} ${filtrado ? "com esses filtros" : lojas.length > 1 ? "nesta loja" : "ainda"}`}
          text={filtrado ? "Tente outra busca ou outro período." : undefined}
        />
      )}
      {estado === "ok" && (
        <TabelaResponsiva rotulo={tipo.rotulo} paginada className="table-wrap" reiniciar={`${tipo.id}:${lista.data?.total}`}>
          <table>
            <thead>
              <tr>
                <th>Documento</th>
                <th>{tipo.id === "pagamentos" || tipo.id === "recebimentos" ? "Vencimento" : "Data"}</th>
                <th>Situação</th>
                <th className="r">Valor</th>
              </tr>
            </thead>
            <tbody>
              {itens.map((x) => {
                const href = !x.abre || can(x.abre) ? x.href : x.alternativa;
                return (
                <tr key={x.id}>
                  <td className="cell-name">
                    <b>
                      {href ? <LinkLinha href={href}>{x.titulo}</LinkLinha> : x.titulo}
                    </b>
                    {x.detalhe && <small>{x.detalhe}</small>}
                  </td>
                  <td className="muted num">{x.data}</td>
                  <td>
                    <Selo s={x.selo} />
                  </td>
                  <td className="r num">{brl(x.valor)}</td>
                </tr>
                );
              })}
            </tbody>
          </table>
        </TabelaResponsiva>
      )}
      <CarregarMais lista={lista} />
    </div>
  );
}
