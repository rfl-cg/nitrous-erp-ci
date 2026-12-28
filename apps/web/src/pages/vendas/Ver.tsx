import { OQUE } from "../../lib/nomes-apoio";
import { ArrowLeft, ArrowsDownUp, Calculator, CaretDown, ChatCircle, ClockCounterClockwise, CreditCard, Flag, GitDiff, Package, PaperPlaneTilt, PencilSimple, Percent, User } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Fragment, lazy, Suspense, useState } from "react";
import { dataHoraBR } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { Anexos } from "../../ui/Anexos";
import { Empty, Popover, Spinner, Tabs } from "../../ui/ui";
import { ErroApoio, ErroCarregar, erroDoDetalhe } from "../../ui/ErroCarregar";
import { useAcoesDoPedido } from "./acoesDaVenda";
import { AgendarRetorno } from "../agenda/AgendarRetorno";
import { AprovacaoCaixa } from "../../ui/AprovacaoCaixa";
import { ContaVenda } from "./ContaVenda";
import { lerSuporte } from "../../lib/suporte";
import { BlocoAnotacoes, BlocoCliente, BlocoComissao, BlocoDevolucoes, BlocoEnvios, BlocoHistorico, BlocoItens, BlocoPagamento, CartaoDoLink, DadosDoPedido, ExtrasDoPedido, useAnotacoesDoPedido } from "./BlocosDoPedido";
import { JanelasDoPedido } from "./JanelasDoPedido";
import { dataBRd, ETAPA, SituacaoSelo, type Etapa } from "./comum";
import { n2 } from "../../lib/numeros";

const Revisoes = lazy(() => import("./Revisoes"));
const PaginaDoCelular = lazy(() => import("./celular/PaginaDoCelular"));

type Aba = "cliente" | "produtos" | "pagamento" | "devolucoes" | "comissao" | "conta" | "revisoes" | "envios" | "historico" | "anotacoes";

/** No celular o documento tem outra apresentação (CEL-06), baixada só lá. */
export function PedidoVer({ etapa, id }: { etapa: Etapa; id: string }) {
  return useModoUI() === "celular" ? (
    <Suspense fallback={<Spinner />}>
      <PaginaDoCelular key={id} etapa={etapa} id={id} />
    </Suspense>
  ) : (
    <DocumentoNaMesa etapa={etapa} id={id} />
  );
}

function DocumentoNaMesa({ etapa, id }: { etapa: Etapa; id: string }) {
  const E = ETAPA[etapa];
  const can = useCan();
  const [aba, setAba] = useState<Aba>("cliente");
  const p = useQuery({ queryKey: ["pedido", id], queryFn: () => api.call(api.client.GET(`${E.api}/{id}` as "/vendas/{id}", { params: { path: { id } } })) });
  const a = useAcoesDoPedido(etapa, id, p.data);
  const anotacoes = useAnotacoesDoPedido(etapa, id, aba === "anotacoes");

  if (p.isLoading) return <Spinner />;
  if (erroDoDetalhe(p)) return <ErroCarregar q={p} oque={`${E.artigo} ${E.nome}`} />;
  if (!p.data) return <Empty title="Documento não encontrado" action={<Link to={E.rota} className="btn">Voltar</Link>} />;
  const d = p.data;
  const { numero, convertido, situacoes, motivos } = a;
  const sit = convertido && d.situacao_orcamento ? d.situacao_orcamento : d.situacao;
  const tituloAba: [Aba, string, React.ReactNode][] = [
    ["cliente", "Cliente", <User className="ic sm" key="c" />],
    ["produtos", "Itens", <Package className="ic sm" key="p" />],
    ["pagamento", "Pagamento", <CreditCard className="ic sm" key="g" />],
    ...(etapa === "venda" && can("vendas.devolucoes.ver") ? ([["devolucoes", "Devoluções", <ArrowsDownUp className="ic sm" key="v" />]] as [Aba, string, React.ReactNode][]) : []),
    ...(etapa === "venda" ? ([["comissao", "Comissão", <Percent className="ic sm" key="m" />]] as [Aba, string, React.ReactNode][]) : []),
    ...(etapa === "venda" && can("relatorios.custos.ver") && !lerSuporte() ? ([["conta", "Conta da venda", <Calculator className="ic sm" key="cv" />]] as [Aba, string, React.ReactNode][]) : []),
    ...(etapa === "orcamento" ? ([["revisoes", "Revisões", <GitDiff className="ic sm" key="rv" />]] as [Aba, string, React.ReactNode][]) : []),
    ["envios", "Envios", <PaperPlaneTilt className="ic sm" key="e" />],
    ["historico", "Histórico", <ClockCounterClockwise className="ic sm" key="h" />],
    ["anotacoes", "Anotações", <ChatCircle className="ic sm" key="a" />],
  ];

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to={E.rota} className="back">
              <ArrowLeft className="ic sm" /> {E.plural}
            </Link>
          </div>
          <h1 style={{ display: "flex", alignItems: "center", gap: 10 }}>
            {E.Nome} nº {numero} <SituacaoSelo s={sit} />
            {convertido && (
              <Link to="/vendas/$id" params={{ id }} className="conv" style={{ fontSize: 13 }}>
                convertido na venda nº {d.numero_venda}
              </Link>
            )}
            {etapa === "venda" && d.numero_orcamento && <span className="pill-t">do orçamento nº {d.numero_orcamento}</span>}
            {d.importado && <span className="pill-t" data-testid="selo-importado" title="Importado de planilha: histórico, sem estoque nem financeiro">importado</span>}
          </h1>
          <div className="sub">
            Criado em {dataHoraBR(d.criado_em)}
            {d.criado_por && ` por ${d.criado_por}`}
          </div>
        </div>
        <div className="actions ver-acoes">
          {d.cliente_id && <AgendarRetorno cliente={{ id: d.cliente_id, nome: d.cliente_fantasia || d.cliente_nome }} origemTipo="pedido" origemId={id} titulo={`Retorno sobre ${etapa === "venda" ? "a venda" : "o orçamento"} nº ${(etapa === "venda" ? d.numero_venda : d.numero_orcamento) ?? ""} · ${d.cliente_fantasia || d.cliente_nome}`} />}
          <Popover
            align="right"
            trigger={({ toggle, ref, open }) => (
              <button ref={ref} className="btn" onClick={toggle} aria-expanded={open} data-testid="compartilhar">
                <PaperPlaneTilt className="ic" />
                Compartilhar <CaretDown className="ic sm" />
              </button>
            )}
          >
            {(close) => (
              <>
                {a.compartilhar.map((x) => (
                  <button key={x.id} className="it" onClick={() => (close(), x.aoTocar())} data-testid={x.testid}>
                    <x.icone className="ic" />
                    {x.rotulo}
                  </button>
                ))}
              </>
            )}
          </Popover>
          <Popover
            align="right"
            trigger={({ toggle, ref, open }) => (
              <button ref={ref} className="btn primary" onClick={toggle} aria-expanded={open} data-testid="acoes-pedido">
                <PencilSimple className="ic" />
                Editar <CaretDown className="ic sm" />
              </button>
            )}
          >
            {(close) => (
              <>
                {a.doDocumento.map((x) =>
                  x.id === "editar" ? (
                    <Link key={x.id} to={`${E.rota}/$id/editar`} params={{ id }} className="it" onClick={close}>
                      <x.icone className="ic" />
                      {x.rotulo}
                    </Link>
                  ) : x.id === "situacao" ? (
                    <div key={x.id} className="it" style={{ display: "block", cursor: "default" }}>
                      <small className="muted" style={{ display: "flex", alignItems: "center", gap: 4, marginBottom: 4 }}>
                        <Flag className="ic sm" /> {x.rotulo}
                      </small>
                      <select value={d.situacao.id} onChange={(e) => (close(), a.trocar(e.target.value))} aria-label="Alterar situação" style={{ width: "100%" }}>
                        {(situacoes.data ?? []).map((s) => (
                          <option key={s.id} value={s.id}>
                            {s.nome}
                          </option>
                        ))}
                      </select>
                      {/* os motivos de perda só valem ao cancelar ou perder um orçamento: sem eles a troca grava sem pedir o motivo */}
                      <ErroApoio consultas={etapa === "orcamento" ? [[situacoes, OQUE.situacoes], [motivos, OQUE.motivosPerda]] : [[situacoes, OQUE.situacoes]]} />
                    </div>
                  ) : (
                    <Fragment key={x.id}>
                      {x.perigo && <div className="sep" />}
                      <button className="it" style={x.perigo ? { color: "var(--danger)" } : undefined} onClick={() => (close(), x.aoTocar())} data-testid={x.testid}>
                        <x.icone className="ic" />
                        {x.rotulo}
                      </button>
                    </Fragment>
                  ),
                )}
              </>
            )}
          </Popover>
        </div>
      </div>

      <div className="ped-ver">
        <div>
          <div className="ped-card reveal">
            <div className="top">
              <div>
                <small>{E.Nome}</small>
                <b>nº {numero}</b>
              </div>
              <div>
                <small>Data</small>
                <b>{dataBRd(etapa === "venda" ? d.data_venda : d.data_orcamento)}</b>
              </div>
              <div className="valor num" data-testid="valor-pedido">
                <sup>R$</sup>
                {n2(d.total)}
              </div>
            </div>
            <DadosDoPedido etapa={etapa} d={d} sit={sit} convertido={convertido} />
          </div>
          <div className="ped-card reveal">
            <CartaoDoLink etapa={etapa} id={id} d={d} a={a} />
          </div>
          <div className="ped-card reveal">
            <Anexos entidade="pedido" id={id} podeEditar={can(`${E.perm}.editar`)} variante="cartao" />
          </div>
        </div>

        <div>
          {/* ALC-02: alçada de venda (também na venda já concretizada: editar para mais, ou reativar, pede aprovação) */}
          <AprovacaoCaixa tipo="venda" alvoId={id} lancada={d.situacao.lanca_estoque || d.situacao.lanca_financeiro} />
          {d.avisos_cadastro.length > 0 && (
            <div className="aviso-cadastro" role="note" data-testid="avisos-cadastro">
              {d.avisos_cadastro.map((aviso, i) => (
                <p key={i}>
                  <b>{aviso.nome}</b>: {aviso.texto}
                </p>
              ))}
            </div>
          )}
          <Tabs items={tituloAba.map(([v, l, ic]) => ({ value: v, label: <span style={{ display: "inline-flex", gap: 6, alignItems: "center" }}>{ic}{l}</span> }))} value={aba} onChange={setAba} />
          <div className="ped-card reveal">
            {aba === "cliente" && <BlocoCliente d={d} />}
            {aba === "produtos" && <BlocoItens d={d} />}
            {aba === "pagamento" && <BlocoPagamento d={d} />}
            {aba === "devolucoes" && <BlocoDevolucoes id={id} />}
            {aba === "comissao" && <BlocoComissao d={d} />}
            {aba === "conta" && <ContaVenda id={id} />}
            {aba === "revisoes" && <Suspense fallback={<Spinner />}><Revisoes id={id} versao={d.atualizado_em} podeCriar={can("vendas.orcamentos.editar") && !convertido} podeRestaurar={a.podeEditar} aoMudar={a.recarregar} /></Suspense>}
            {aba === "envios" && <BlocoEnvios etapa={etapa} id={id} />}
            {aba === "historico" && <BlocoHistorico etapa={etapa} id={id} />}
            {aba === "anotacoes" && <BlocoAnotacoes a={anotacoes} />}
          </div>
          <ExtrasDoPedido etapa={etapa} id={id} d={d} />
        </div>
      </div>
      <JanelasDoPedido etapa={etapa} id={id} d={d} a={a} />
    </>
  );
}
