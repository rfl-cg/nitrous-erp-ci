// Comissões e Fechamentos no celular (CEL-08, desenho `comissoes.webp`):
// resumo em cartões, lista de vendedores tocável com detalhamento em folha, filtros de período/vendedor/loja e fechamento com prévia.
import type { Schemas } from "@nitrous/api-client";
import { ArrowCounterClockwise, CaretDown, Export, HandCoins, LockKey } from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { capitalizar, fmtData, fmtMesAno, hojeISO } from "../../../lib/datas";
import { msgErroLeitura } from "../../../lib/erro";
import { brl, plural } from "../../../lib/format";
import { useFuncionarios } from "../../../lib/listas-apoio";
import { mesComTeto } from "../../../lib/mes-com-teto";
import { numeroAte } from "../../../lib/numeros";
import { useCan, useMe } from "../../../lib/session";
import { Folha, FolhaDeFiltros } from "../../../ui/celular/Folha";
import { Linha, type Tom } from "../../../ui/celular/Linha";
import { ListaCelular } from "../../../ui/celular/ListaCelular";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { somar } from "../../../ui/celular/grupos";
import { CorpoDaLista } from "../../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { SelectBusca } from "../../../ui/SelectBusca";
import { Button, Empty, Field, Input, Select, Spinner } from "../../../ui/ui";
import { dataBRd, periodoDoMes } from "../comum";
import {
  exportarCSVComissoes,
  LIBERACAO_COMISSAO,
  PAGAMENTO_COMISSAO,
  SITUACAO_FECHAMENTO,
  useAcoesFechamentoComissoes,
  useComissoesFechamentosQuery,
  useComissoesRelatorioQuery,
  usePreviaFechamentoQuery,
} from "../comissoes-regras";
import "../../../ui/celular/ficha.css";
import "./pos-venda-celular.css";

type VendedorComissao = Schemas["RelatorioComissoes"]["vendedores"][number];

function rotuloPeriodo(de: string, ate: string): string {
  if (!de && !ate) return "Período";
  if (de && ate && de.slice(0, 7) === ate.slice(0, 7) && de.endsWith("-01")) {
    const [a, m] = de.split("-").map(Number);
    const ultimoDia = new Date(a, m, 0).getDate();
    if (Number(ate.slice(8, 10)) === ultimoDia) return capitalizar(fmtMesAno(new Date(a, m - 1, 1)));
  }
  return `${de ? dataBRd(de) : "…"} a ${ate ? dataBRd(ate) : "…"}`;
}

export function ComissoesRelatorioCelular() {
  const can = useCan();
  const me = useMe();
  const inicial = periodoDoMes();
  const [f, setF] = useEstadoDaTela("comissoes:filtro", { de: inicial.de, ate: inicial.ate, vendedor: "", loja: "" });
  const todos = can("vendas.comissoes.todos");
  const funcionarios = useFuncionarios({ enabled: todos && can("cadastros.funcionarios.ver") });
  const rel = useComissoesRelatorioQuery(f);
  const [filtrosAberto, setFiltrosAberto] = useState(false);
  const [rascunho, setRascunho] = useState(f);
  const [detalhe, setDetalhe] = useState<VendedorComissao | null>(null);
  const r = rel.data;

  const abrirFiltros = () => {
    setRascunho(f);
    setFiltrosAberto(true);
  };
  const aplicarFiltros = () => {
    setF(rascunho);
    setFiltrosAberto(false);
  };
  const limparFiltros = () => {
    const mes = mesComTeto(0);
    const limpo = { de: mes.de, ate: mes.ate, vendedor: "", loja: "" };
    setRascunho(limpo);
    setF(limpo);
    setFiltrosAberto(false);
  };

  return (
    <div className="c8-cel">
      <Tela
        nome="comissoes"
        topo={
          <header className="cel-topo">
            <div className="cel-topo-titulo">
              <h1>Comissões</h1>
              <button type="button" className="cel-topo-sub" onClick={abrirFiltros} aria-label="Filtrar período e vendedores">
                {rotuloPeriodo(f.de, f.ate)}
                <CaretDown aria-hidden="true" />
              </button>
            </div>
            <button
              type="button"
              className="cel-topo-bt"
              aria-label="Exportar CSV"
              disabled={!r || rel.isFetching || rel.isError || r.vendedores.length === 0}
              onClick={() => r && exportarCSVComissoes(r)}
              data-testid="comissoes-exportar"
            >
              <Export aria-hidden="true" />
            </button>
          </header>
        }
      >
        {todos && <ErroApoio consultas={[[funcionarios, "os vendedores"]]} />}
        {can("vendas.comissoes.fechar|vendas.comissoes.ver|vendas.comissoes.todos") && (
          <Link className="btn cel-bt largo" to="/vendas/comissoes/fechamentos" data-testid="comissoes-fechamentos">
            <LockKey aria-hidden="true" />
            {can("vendas.comissoes.fechar") ? "Fechar comissões" : "Fechamentos"}
          </Link>
        )}
        <AvisoAtualizar q={rel} />
        <CorpoDaLista
          q={rel}
          oque="as comissões"
          vazio={
            r && r.vendedores.length === 0 ? (
              <Empty
                icon={<HandCoins className="ic" />}
                title="Nenhuma comissão no período"
                text={`De ${dataBRd(r.de)} a ${dataBRd(r.ate)}, nenhuma venda concretizada ou devolução gerou comissão. São consideradas apenas vendas com vendedor definido.`}
              />
            ) : null
          }
        >
          {r && (
            <>
              <div className="c8-resumo-2" data-testid="comissoes-resumo">
                <div className="c8-resumo-card">
                  <span>Comissão</span>
                  <strong className={Number(r.total_comissao) < 0 ? "neg" : undefined} data-testid="comissoes-total">{brl(r.total_comissao)}</strong>
                  <small>{r.vendedores.length} {plural(r.vendedores.length, "vendedor", "vendedores")} · {r.qtd_vendas} {plural(r.qtd_vendas, "venda", "vendas")}</small>
                </div>
                <div className="c8-resumo-card">
                  <span>Base de cálculo</span>
                  <strong>{brl(r.total_base)}</strong>
                  <small>{r.qtd_devolucoes} {plural(r.qtd_devolucoes, "devolução", "devoluções")} · abatido {brl(r.total_abatido)}</small>
                </div>
              </div>

              <Secao titulo="Vendedores">
                <ul className="cel-cartao cel-lista" aria-label="Comissões por vendedor">
                  {r.vendedores.map((v) => (
                    <Linha
                      key={v.vendedor_id}
                      testid={`comissao-${v.nome}`}
                      titulo={v.nome}
                      secundaria={`Base ${brl(v.base)} · ${numeroAte(Number(v.percentual), 3)} %`}
                      valor={brl(v.comissao)}
                      situacao={{ texto: LIBERACAO_COMISSAO[v.liberacao], tom: Number(v.comissao) < 0 ? "perigo" : "neutro" }}
                      seta
                      aoTocar={() => setDetalhe(v)}
                    />
                  ))}
                </ul>
              </Secao>

              <p className="c8-mudo">
                Integral: a comissão é lançada no dia da venda concretizada. Ao receber: proporcional ao valor pago pelo cliente no período. Cada item usa sua comissão ou o percentual padrão do vendedor, após descontos e sem frete. Devoluções são abatidas na data em que ocorreram. Vendas canceladas não são consideradas.
              </p>
            </>
          )}
        </CorpoDaLista>
      </Tela>

      <FolhaDeFiltros aberta={filtrosAberto} titulo="Filtrar comissões" onFechar={() => setFiltrosAberto(false)} onLimpar={limparFiltros} onAplicar={aplicarFiltros}>
        <div className="c8-pilha">
          <div className="c8-linha-acoes">
            <Button type="button" className="cel-bt" onClick={() => setRascunho((v) => ({ ...v, ...mesComTeto(-1) }))}>
              Mês passado
            </Button>
            <Button type="button" className="cel-bt" onClick={() => setRascunho((v) => ({ ...v, ...mesComTeto(0) }))}>
              Este mês
            </Button>
          </div>
          <div className="c8-par">
            <Field label="De">
              <Input type="date" value={rascunho.de} onChange={(e) => setRascunho({ ...rascunho, de: e.target.value })} aria-label="Comissões de" data-testid="comissoes-de" />
            </Field>
            <Field label="Até">
              <Input type="date" value={rascunho.ate} onChange={(e) => setRascunho({ ...rascunho, ate: e.target.value })} aria-label="Comissões até" data-testid="comissoes-ate" />
            </Field>
          </div>
          {todos && (
            <Field label="Vendedor">
              <SelectBusca
                value={rascunho.vendedor}
                onChange={(e) => setRascunho({ ...rascunho, vendedor: e.target.value })}
                placeholder="Todos os vendedores"
                options={(funcionarios.data?.items ?? []).map((x) => ({ value: x.id, label: x.nome }))}
                aria-label="Vendedor"
              />
            </Field>
          )}
          <Field label="Loja">
            <Select
              value={rascunho.loja}
              onChange={(e) => setRascunho({ ...rascunho, loja: e.target.value })}
              placeholder={me.data?.loja_atual?.nome ?? "Loja atual"}
              options={[{ value: "todas", label: "Todas as lojas" }, ...(me.data?.lojas ?? []).map((l) => ({ value: l.id, label: l.nome }))]}
              aria-label="Loja"
            />
          </Field>
        </div>
      </FolhaDeFiltros>

      <Folha aberta={Boolean(detalhe)} onFechar={() => setDetalhe(null)} titulo={detalhe?.nome ?? "Comissões"}>
        {detalhe && (
          <div className="c8-pilha">
            <p className="c8-mudo">
              {numeroAte(Number(detalhe.percentual), 3)} % · {LIBERACAO_COMISSAO[detalhe.liberacao]} · Percentual padrão; itens podem ter comissão própria.
            </p>
            <dl className="cel-cartao cel-dados">
              <div><dt>Vendas</dt><dd>{detalhe.vendas.length}</dd></div>
              <div><dt>Base</dt><dd>{brl(detalhe.base)}</dd></div>
              <div><dt>Comissão</dt><dd data-tom={Number(detalhe.comissao) < 0 ? "perigo" : undefined}>{brl(detalhe.comissao)}</dd></div>
            </dl>
            {(detalhe.vendas ?? []).length > 0 && (
              <Secao titulo="Vendas">
                <ul className="cel-cartao cel-lista">
                  {detalhe.vendas.map((x) => (
                    <li key={x.pedido_id} className="c8-item-cartao">
                      <div className="c8-item-topo">
                        <div className="c8-item-info">
                          <strong>
                            <Link to="/vendas/$id" params={{ id: x.pedido_id }} className="c8-link-inline" onClick={() => setDetalhe(null)}>
                              Venda nº {x.numero_venda}
                            </Link>
                          </strong>
                          <small>{[x.cliente_nome || "Consumidor", dataBRd(x.data), x.loja_nome].filter(Boolean).join(" · ")}</small>
                          <small>
                            Total {brl(x.total)}
                            {detalhe.liberacao === "parcial" ? ` · Recebido ${brl(x.recebido)}` : ""}
                            {` · Base ${brl(x.base)}`}
                          </small>
                        </div>
                        <div className="c8-item-fim">
                          <span className="c8-item-valor">{brl(x.comissao)}</span>
                        </div>
                      </div>
                    </li>
                  ))}
                </ul>
              </Secao>
            )}
            {(detalhe.devolucoes ?? []).length > 0 && (
              <Secao titulo="Devoluções abatidas">
                <ul className="cel-cartao cel-lista">
                  {detalhe.devolucoes.map((d) => (
                    <li key={d.devolucao_id} className="c8-item-cartao">
                      <div className="c8-item-topo">
                        <div className="c8-item-info">
                          <strong>
                            <Link to="/vendas/$id" params={{ id: d.pedido_id }} className="c8-link-inline" onClick={() => setDetalhe(null)}>
                              {d.tipo === "troca" ? "Troca" : "Devolução"} nº {d.codigo} (venda {d.numero_venda})
                            </Link>
                          </strong>
                          <small>{[d.cliente_nome || "Consumidor", dataBRd(d.data), d.loja_nome].filter(Boolean).join(" · ")}</small>
                          <small>Valor {brl(d.valor)} · Base {brl(d.base)}</small>
                        </div>
                        <div className="c8-item-fim">
                          <span className={`c8-item-valor ${Number(d.comissao) < 0 ? "neg" : ""}`}>{brl(d.comissao)}</span>
                        </div>
                      </div>
                    </li>
                  ))}
                </ul>
              </Secao>
            )}
          </div>
        )}
      </Folha>
    </div>
  );
}

export function ComissoesFechamentosCelular() {
  const can = useCan();
  const nav = useNavigate();
  const passado = periodoDoMes(-1);
  const [f, setF] = useEstadoDaTela("fechamento:filtro", { de: passado.de, ate: passado.ate, vendedor: "" });
  const [previa, setPrevia] = useEstadoDaTela("fechamento:previa", false);
  const fechar = can("vendas.comissoes.fechar");
  const todos = can("vendas.comissoes.todos");
  const funcionarios = useFuncionarios({ enabled: todos && can("cadastros.funcionarios.ver") });
  const lista = useComissoesFechamentosQuery();
  const pr = usePreviaFechamentoQuery(f, previa && fechar);
  const { salvando, confirmar, desfazer, node } = useAcoesFechamentoComissoes(f, () => setPrevia(false));
  const itens = lista.data ?? [];
  const p = pr.data;
  const aFechar = p?.vendedores.filter((v) => v.situacao === "fechar") ?? [];
  const aGuardar = p?.vendedores.filter((v) => v.situacao === "sem_saldo" && (v.vendas.length > 0 || v.devolucoes.length > 0)) ?? [];
  const max = hojeISO();

  const ativos = itens.filter((x) => !x.desfeito_em && x.pagamento !== "cancelado");
  // o pagamento em parte conta nos dois cartões: o que falta em «a pagar», o que já saiu em «pagas»
  const aPagarLista = ativos.filter((x) => x.pagamento === "em_aberto" || x.pagamento === "parcial");
  const pagasLista = ativos.filter((x) => x.pagamento === "pago" || x.pagamento === "parcial");
  const totalAPagar = somar(aPagarLista, (x) => x.total) - somar(aPagarLista, (x) => x.valor_pago);
  const totalPagas = somar(pagasLista, (x) => x.valor_pago);

  const tomPagamento = (x: (typeof itens)[number]): Tom => {
    if (x.desfeito_em || x.pagamento === "cancelado") return "neutro";
    if (x.pagamento === "pago") return "sucesso";
    return "aviso";
  };

  return (
    <div className="c8-cel">
      <Tela
        nome="comissoes-fechamentos"
        topo={
          <Topo
            titulo="Fechamento de comissões"
            aoVoltar={() => void nav({ to: "/vendas/comissoes", replace: true })}
          />
        }
      >
        {fechar && <ErroApoio consultas={[[funcionarios, "os vendedores"]]} />}

        {itens.length > 0 && (
          <div className="c8-resumo-2">
            <div className="c8-resumo-card">
              <span>Comissões a pagar</span>
              <strong>{brl(totalAPagar)}</strong>
              <small>{aPagarLista.length} {plural(aPagarLista.length, "fechamento", "fechamentos")}</small>
            </div>
            <div className="c8-resumo-card">
              <span>Comissões pagas</span>
              <strong>{brl(totalPagas)}</strong>
              <small>{pagasLista.length} {plural(pagasLista.length, "fechamento", "fechamentos")}</small>
            </div>
          </div>
        )}

        {fechar && (
          <section className="c8-bloco" aria-label="Fechar comissões">
            <h2>Novo fechamento</h2>
            <div className="c8-linha-acoes">
              <Button type="button" className="cel-bt" onClick={() => setF((v) => ({ ...v, ...mesComTeto(-1, hojeISO()) }))}>
                Mês passado
              </Button>
              <Button type="button" className="cel-bt" onClick={() => setF((v) => ({ ...v, ...mesComTeto(0, hojeISO()) }))}>
                Este mês
              </Button>
            </div>
            <div className="c8-par">
              <Field label="De">
                <Input type="date" max={max} value={f.de} onChange={(e) => setF({ ...f, de: e.target.value })} aria-label="Fechar comissões de" data-testid="fechamento-de" />
              </Field>
              <Field label="Até">
                <Input type="date" max={max} value={f.ate} onChange={(e) => setF({ ...f, ate: e.target.value })} aria-label="Fechar comissões até" data-testid="fechamento-ate" />
              </Field>
            </div>
            <Field label="Vendedor">
              <SelectBusca
                value={f.vendedor}
                onChange={(e) => setF({ ...f, vendedor: e.target.value })}
                placeholder="Todos os vendedores"
                options={(funcionarios.data?.items ?? []).map((x) => ({ value: x.id, label: x.nome }))}
                aria-label="Vendedor"
              />
            </Field>
            <Button type="button" className="cel-bt primary alto largo" onClick={() => setPrevia(true)} disabled={!f.de || !f.ate} data-testid="fechamento-abrir">
              <LockKey aria-hidden="true" />
              Fechar comissões
            </Button>
          </section>
        )}

        <Secao titulo="Fechamentos">
          <div data-testid="fechamentos-lista">
            <ListaCelular
              consulta={lista}
              oque="os fechamentos"
              rotulo="Fechamentos de comissões"
              itens={itens}
              chave={(x) => x.id}
              vazio={
                <Empty
                  icon={<HandCoins className="ic" />}
                  title="Nenhum fechamento ainda"
                  text={fechar ? "Selecione o período e feche as comissões: cada vendedor gera uma conta a pagar, e as vendas não são incluídas novamente." : "Quando o seu fechamento de comissões for feito, ele aparece aqui."}
                />
              }
              linha={(x) => (
                <li className="c8-item-cartao" data-testid={`fechamento-${x.vendedor_nome}`}>
                  <div className="c8-item-topo">
                    <div className="c8-item-info">
                      <strong>{x.vendedor_nome}</strong>
                      <small>{dataBRd(x.de)} a {dataBRd(x.ate)} · Conta nº {x.lancamento_numero}</small>
                      <small>Estornos {brl(x.estornos)} · Fechado em {fmtData(x.fechado_em)}</small>
                    </div>
                    <div className="c8-item-fim">
                      <span className="c8-item-valor">{brl(x.total)}</span>
                      <span className="cel-situacao" data-tom={tomPagamento(x)}>
                        {x.desfeito_em ? "Desfeito" : PAGAMENTO_COMISSAO[x.pagamento]}
                      </span>
                    </div>
                  </div>
                  {fechar && x.pode_desfazer && (
                    <div className="c8-item-rodape">
                      <button type="button" className="btn ghost" onClick={() => void desfazer(x)} data-testid="fechamento-desfazer">
                        <ArrowCounterClockwise className="ic" aria-hidden="true" />
                        Desfazer
                      </button>
                    </div>
                  )}
                </li>
              )}
            />
          </div>
        </Secao>
      </Tela>

      <Folha
        aberta={previa}
        onFechar={() => setPrevia(false)}
        titulo={`Fechar ${dataBRd(f.de)} a ${dataBRd(f.ate)}`}
        rodape={
          <>
            <Button type="button" className="cel-bt alto" onClick={() => setPrevia(false)}>
              Cancelar
            </Button>
            <Button
              type="button"
              className="cel-bt primary alto"
              carregando={salvando}
              disabled={!p || aFechar.length + aGuardar.length === 0}
              onClick={() => p && void confirmar(p)}
              data-testid="fechamento-confirmar"
            >
              {p && aFechar.length > 0
                ? `Fechar e gerar ${aFechar.length} ${plural(aFechar.length, "conta", "contas")}: ${brl(p.total)}`
                : p && aGuardar.length > 0
                  ? "Manter o saldo a descontar"
                  : "Nenhuma comissão a fechar"}
            </Button>
          </>
        }
      >
        {estadoDaLista(pr, !p) === "erro" ? (
          <ErroCarregar q={pr} oque="a prévia do fechamento" titulo={msgErroLeitura(pr.error, "Não foi possível montar a prévia.")} />
        ) : pr.isLoading || !p ? (
          <Spinner />
        ) : p.vendedores.length === 0 ? (
          <Empty title="Nenhuma comissão neste período" />
        ) : (
          <div className="c8-pilha" data-testid="fechamento-previa">
            {p.vendedores.map((v) => (
              <section key={v.vendedor_id} className="c8-bloco" data-testid={`previa-${v.nome}`}>
                <div className="c8-item-topo">
                  <div className="c8-item-info">
                    <strong>{v.nome}</strong>
                    <small>
                      {SITUACAO_FECHAMENTO[v.situacao]}
                      {v.motivo ? `: ${v.motivo}` : ""}
                    </small>
                  </div>
                  <div className="c8-item-fim">
                    <span className="c8-item-valor">{brl(v.total)}</span>
                    <span className="cel-situacao">A pagar</span>
                  </div>
                </div>
                <dl className="cel-cartao cel-dados">
                  <div><dt>Vendas</dt><dd>{brl(v.bruto)}</dd></div>
                  <div><dt>Estornos</dt><dd data-tom="perigo">{brl(v.estornos)}</dd></div>
                  {Number(v.saldo_anterior) > 0 && <div><dt>Saldo anterior</dt><dd data-tom="perigo">{brl(v.saldo_anterior)}</dd></div>}
                </dl>
                {v.avisos.map((a) => (
                  <p key={a} className="c8-mudo" role="note" data-testid="previa-aviso">
                    Atenção: {a}
                  </p>
                ))}
                {(v.ja_fechadas > 0 || v.tardias > 0) && (
                  <p className="c8-mudo">
                    {v.ja_fechadas > 0 ? `${v.ja_fechadas} ${plural(v.ja_fechadas, "venda já fechada não foi incluída", "vendas já fechadas não foram incluídas")}. ` : ""}
                    {v.tardias > 0 ? `${v.tardias} ${plural(v.tardias, "venda ou devolução de período já fechado entra", "vendas ou devoluções de período já fechado entram")} aqui.` : ""}
                  </p>
                )}
              </section>
            ))}
          </div>
        )}
      </Folha>
      {node}
    </div>
  );
}


