// Os campos da busca avançada de vendas e de orçamentos, num lugar só: o computador mostra na grade, o celular na folha
// «Filtrar» (CEL-06). A tela diz o que muda; aqui ficam as opções e quem vê cada campo.
import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { buscarClientesCadastro, useCentros, useFuncionarios, RECENTES_CLIENTE } from "../../lib/listas-apoio";
import { digits } from "../../lib/format";
import { OQUE } from "../../lib/nomes-apoio";
import { api, useCan, useMe } from "../../lib/session";
import { CampoEscolhido } from "../../ui/CampoEscolhido";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { Destaque } from "../../ui/Sugestao";
import { Field, Select } from "../../ui/ui";
import { ValorCampoExtra } from "../cadastros/FiltroCampoExtra";
import { BuscaItem } from "../estoque/comum";
import { BuscaSelect } from "../itens/comum";
import { useCanais, useMotivosPerda, type Etapa } from "./comum";
import type { Escolhido, Filtros } from "./filtrosDaLista";

/** Os campos extras que a empresa criou para o documento desta etapa. */
export const useCamposExtrasDoPedido = (etapa: Etapa) =>
  useQuery({ queryKey: ["campos-extras", etapa], queryFn: () => api.call(api.client.GET("/campos-extras", { params: { query: { entidade: etapa } } })), staleTime: 60_000 });

type Props = {
  etapa: Etapa;
  f: Filtros;
  aoMudar: (f: Filtros) => void;
  cliente: Escolhido;
  aoEscolherCliente: (c: Escolhido) => void;
  item: Escolhido;
  aoEscolherItem: (i: Escolhido) => void;
  /** O campo «Loja» no lugar de sempre; o celular o mostra antes e passa vazio. */
  campoLoja?: ReactNode;
};

export function CamposDaBusca({ etapa, f, aoMudar, cliente, aoEscolherCliente, item, aoEscolherItem, campoLoja }: Props) {
  // erro-silencioso: exibido por ErroApoio em Lista.tsx, ListaDoCelular.tsx e FiltroDoCelular.tsx
  const canais = useCanais();
  // erro-silencioso: exibido por ErroApoio em Lista.tsx, ListaDoCelular.tsx e FiltroDoCelular.tsx
  const motivos = useMotivosPerda();
  // erro-silencioso: exibido por ErroApoio em Lista.tsx, ListaDoCelular.tsx e FiltroDoCelular.tsx
  const centros = useCentros({ retry: false });
  // erro-silencioso: exibido por ErroDosCamposExtras em Lista.tsx e FiltroDoCelular.tsx
  const extras = useCamposExtrasDoPedido(etapa);
  return (
    <>
      <Field label="Código">
        <input className="num" inputMode="numeric" value={f.numero} onChange={(e) => aoMudar({ ...f, numero: digits(e.target.value) })} aria-label="Código" />
      </Field>
      <Field label="Entrega de">
        <input type="date" value={f.entrega_de} onChange={(e) => aoMudar({ ...f, entrega_de: e.target.value })} aria-label="Entrega de" />
      </Field>
      <Field label="Entrega até">
        <input type="date" value={f.entrega_ate} onChange={(e) => aoMudar({ ...f, entrega_ate: e.target.value })} aria-label="Entrega até" />
      </Field>
      {campoLoja}
      {etapa === "orcamento" && (
        <>
          <Field label="Validade">
            <Select value={f.vencidos} onChange={(e) => aoMudar({ ...f, vencidos: e.target.value })} placeholder="Todos" options={[{ value: "sim", label: "Só vencidos" }]} aria-label="Validade do orçamento" />
          </Field>
          <Field label="Motivo da perda">
            <Select value={f.motivo_perda_id} onChange={(e) => aoMudar({ ...f, motivo_perda_id: e.target.value })} placeholder="Todos" options={(motivos.data ?? []).map((m) => ({ value: m.id, label: m.nome }))} aria-label="Motivo da perda" />
          </Field>
        </>
      )}
      <Field label="Assinatura">
        <Select value={f.aguardando} onChange={(e) => aoMudar({ ...f, aguardando: e.target.value })} placeholder="Todas" options={[{ value: "sim", label: "Aguardando assinatura" }]} aria-label="Assinatura do documento" />
      </Field>
      <Field label="Canal de venda">
        <Select value={f.canal_id} onChange={(e) => aoMudar({ ...f, canal_id: e.target.value })} placeholder="Todos" options={(canais.data ?? []).map((c) => ({ value: c.id, label: c.nome }))} aria-label="Canal" />
      </Field>
      <Field como="div" label="Cliente" span={2}>
        {cliente ? (
          <CampoEscolhido nome={cliente.nome} campo="Cliente do filtro" rotulo="Limpar cliente" onLimpar={() => aoEscolherCliente(null)} />
        ) : (
          <BuscaSelect label="Cliente" placeholder="Digite para buscar" buscar={buscarClientesCadastro} recentes={RECENTES_CLIENTE} render={(p, q) => <Destaque texto={p.nome} q={q} />} onPick={(p) => aoEscolherCliente({ id: p.id, nome: p.nome })} />
        )}
      </Field>
      <Field como="div" label="Produto ou serviço" span={2}>
        {item ? (
          <CampoEscolhido nome={item.nome} campo="Item do filtro" rotulo="Limpar item" onLimpar={() => aoEscolherItem(null)} />
        ) : (
          <div className="addrow" style={{ margin: 0 }}>
            <BuscaItem placeholder="Produto ou serviço" onPick={(s) => aoEscolherItem({ id: s.id, nome: s.nome })} />
          </div>
        )}
      </Field>
      {(centros.data ?? []).length > 0 && (
        <Field label="Centro de custo">
          <Select value={f.centro_custo_id} onChange={(e) => aoMudar({ ...f, centro_custo_id: e.target.value })} placeholder="Todos" options={(centros.data ?? []).map((c) => ({ value: c.id, label: c.nome }))} aria-label="Centro de custo" />
        </Field>
      )}
      {etapa === "venda" && (
        <Field label="Tipo">
          <Select value={f.tipo} onChange={(e) => aoMudar({ ...f, tipo: e.target.value })} placeholder="Produtos e serviços" options={[{ value: "produto", label: "Vendas de produtos" }, { value: "servico", label: "Vendas de serviços" }]} aria-label="Tipo" />
        </Field>
      )}
      {(extras.data ?? []).length > 0 && (
        <>
          <Field label="Campo extra">
            <Select value={f.campo_extra} onChange={(e) => aoMudar({ ...f, campo_extra: e.target.value, valor_extra: "" })} placeholder="Selecione" options={(extras.data ?? []).map((c) => ({ value: c.id, label: c.nome }))} aria-label="Campo extra" />
          </Field>
          <Field label="Valor do campo">
            <ValorCampoExtra campo={(extras.data ?? []).find((c) => c.id === f.campo_extra) ?? { tipo: "texto", opcoes: [] }} valor={f.valor_extra} onChange={(valor_extra) => aoMudar({ ...f, valor_extra })} rotulo="Valor do campo extra" />
          </Field>
        </>
      )}
    </>
  );
}

/** Aviso de que os campos extras não carregaram (fica fora da grade). */
export function ErroDosCamposExtras({ etapa }: { etapa: Etapa }) {
  return <ErroOpcoes q={useCamposExtrasDoPedido(etapa)} oque="os campos extras" />;
}

/** «Loja», só para quem tem mais de uma. «Todas as lojas» soma só as que a pessoa pode ver (o servidor decide quais). */
export function CampoLoja({ f, aoMudar }: { f: Filtros; aoMudar: (f: Filtros) => void }) {
  const me = useMe();
  if ((me.data?.lojas.length ?? 0) <= 1) return null;
  return (
    <Field label="Loja">
      <Select value={f.loja_id} onChange={(e) => aoMudar({ ...f, loja_id: e.target.value })} options={[{ value: "", label: me.data?.loja_atual?.nome ?? "Loja atual" }, { value: "todas", label: "Todas as lojas" }, ...(me.data?.lojas ?? []).filter((l) => l.id !== me.data?.loja_atual?.id).map((l) => ({ value: l.id, label: l.nome }))]} aria-label="Loja" data-testid="filtro-loja" />
    </Field>
  );
}

// «Vendedor», «Valor mínimo» e «Valor máximo» são filtros da tela do celular (CEL-06). No computador só aparecem quando uma
// visão salva os traz, para a lista nunca ficar filtrada por algo que não se vê.
export function CampoVendedor({ f, aoMudar }: { f: Filtros; aoMudar: (f: Filtros) => void }) {
  const vendedores = useFuncionarios({ ativos: true, enabled: useCan()("cadastros.funcionarios.ver") }); // sem a permissão, não pede a lista
  const me = useMe().data;
  // quem não pode listar funcionários ainda vê o próprio nome no filtro com que o Início abriu a lista
  const lista = vendedores.data?.items.map((x) => ({ value: x.id, label: x.nome })) ?? [];
  const opcoes = me && f.vendedor_id === me.funcionario_id && !lista.some((o) => o.value === f.vendedor_id) ? [...lista, { value: f.vendedor_id, label: me.nome }] : lista;
  return (
    <Field label="Vendedor">
      <Select value={f.vendedor_id} onChange={(e) => aoMudar({ ...f, vendedor_id: e.target.value })} placeholder="Todos" options={opcoes} aria-label="Vendedor" />
      <ErroOpcoes q={vendedores} oque={OQUE.vendedores} />
    </Field>
  );
}

export function CamposDeValor({ f, aoMudar }: { f: Filtros; aoMudar: (f: Filtros) => void }) {
  return (
    <>
      <Field label="Valor mínimo">
        <input className="num" inputMode="decimal" placeholder="R$ 0,00" value={f.valor_de} onChange={(e) => aoMudar({ ...f, valor_de: e.target.value })} aria-label="Valor mínimo" />
      </Field>
      <Field label="Valor máximo">
        <input className="num" inputMode="decimal" placeholder="Sem limite" value={f.valor_ate} onChange={(e) => aoMudar({ ...f, valor_ate: e.target.value })} aria-label="Valor máximo" />
      </Field>
    </>
  );
}
