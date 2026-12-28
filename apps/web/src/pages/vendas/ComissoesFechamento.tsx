import { msgErroLeitura } from "../../lib/erro";
import { ArrowCounterClockwise, HandCoins, LockKey } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { lazy, Suspense, useState } from "react";
import { brl, plural } from "../../lib/format";
import { fmtData } from "../../lib/datas";
import { useFuncionarios } from "../../lib/listas-apoio";
import { useCan } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Button, Empty, Modal, Spinner, ThAcoes } from "../../ui/ui";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { dataBRd, periodoDoMes, VendasTabs } from "./comum";
import { FiltroPeriodoVendedor } from "./FiltroPeriodoVendedor";
import { PAGAMENTO_COMISSAO, SITUACAO_FECHAMENTO, useAcoesFechamentoComissoes, useComissoesFechamentosQuery, usePreviaFechamentoQuery } from "./comissoes-regras";

const ComissoesFechamentosCelular = lazy(() => import("./celular/ComissoesCelular").then((m) => ({ default: m.ComissoesFechamentosCelular })));
const PAGAMENTO = PAGAMENTO_COMISSAO;
const SITUACAO = SITUACAO_FECHAMENTO;

/** Vendas › Comissões › Fechamentos (COMIS-01): fecha o período (prévia, uma conta a pagar por vendedor) e lista/desfaz os fechamentos. */
export function ComissoesFechamentos() {
  return useModoUI() === "celular" ? (
    <Suspense fallback={<Spinner />}>
      <ComissoesFechamentosCelular />
    </Suspense>
  ) : (
    <ComissoesFechamentosMesa />
  );
}

function ComissoesFechamentosMesa() {
  const can = useCan();
  const passado = periodoDoMes(-1);
  const [f, setF] = useState({ de: passado.de, ate: passado.ate, vendedor: "" });
  const [previa, setPrevia] = useState(false);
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

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Vendas</div>
          <h1>Fechamento de comissões</h1>
        </div>
        <div className="actions">
          <Link className="btn" to="/vendas/comissoes">
            Relatório de comissões
          </Link>
        </div>
      </div>
      <VendasTabs />
      {fechar && (
        <div className="toolbar reveal">
          {/* só dá para fechar até hoje */}
          <FiltroPeriodoVendedor valor={f} onChange={setF} nome="Fechar comissões" testid="fechamento" ateHoje vendedores={funcionarios.data?.items ?? []} />
          <button className="btn primary" onClick={() => setPrevia(true)} disabled={!f.de || !f.ate} data-testid="fechamento-abrir">
            <LockKey className="ic" />
            Fechar comissões
          </button>
        </div>
      )}
      {fechar && <ErroOpcoes q={funcionarios} oque="os vendedores" />}

      {lista.isError ? (
        <p role="alert">Não foi possível carregar os fechamentos.</p>
      ) : lista.isLoading ? (
        <Spinner />
      ) : itens.length === 0 ? (
        <Empty icon={<HandCoins className="ic" />} title="Nenhum fechamento ainda" text={fechar ? "Selecione o período e feche as comissões: cada vendedor gera uma conta a pagar, e as vendas não são incluídas novamente." : "Quando o seu fechamento de comissões for feito, ele aparece aqui."} />
      ) : (
        <TabelaResponsiva rotulo="Fechamento de comissões"
          className="table-wrap reveal"
          colunas={[
            { id: "vendedor", label: "Vendedor", prioridade: 1 },
            { id: "periodo", label: "Período", prioridade: 1 },
            { id: "total", label: "Total", prioridade: 1 },
            { id: "estornos", label: "Estornos", prioridade: 2 },
            { id: "conta", label: "Conta a pagar", prioridade: 2 },
            { id: "situacao", label: "Situação", prioridade: 1 },
            { id: "fechado", label: "Fechado em", prioridade: 3 },
            { id: "acoes", label: "", prioridade: 1, papel: "acoes" },
          ]}
        >
          <table data-testid="fechamentos-lista">
            <thead>
              <tr>
                <th>Vendedor</th>
                <th>Período</th>
                <th className="r">Total</th>
                <th className="r">Estornos</th>
                <th>Conta a pagar</th>
                <th>Situação</th>
                <th>Fechado em</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {itens.map((x) => (
                <tr key={x.id} data-testid={`fechamento-${x.vendedor_nome}`}>
                  <td>{x.vendedor_nome}</td>
                  <td>
                    {dataBRd(x.de)} a {dataBRd(x.ate)}
                  </td>
                  <td className="r num">{brl(x.total)}</td>
                  <td className="r num">{brl(x.estornos)}</td>
                  <td>Nº {x.lancamento_numero}</td>
                  <td>{x.desfeito_em ? "Desfeito" : PAGAMENTO[x.pagamento]}</td>
                  <td>{fmtData(x.fechado_em)}</td>
                  <td className="r">
                    {fechar && x.pode_desfazer && (
                      <button className="btn ghost sm" onClick={() => desfazer(x)} data-testid="fechamento-desfazer">
                        <ArrowCounterClockwise className="ic" />
                        Desfazer
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
      )}

      <Modal
        open={previa}
        onClose={() => setPrevia(false)}
        title={`Fechar comissões de ${dataBRd(f.de)} a ${dataBRd(f.ate)}`}
        wide
        footer={
          <>
            <button className="btn ghost" onClick={() => setPrevia(false)}>
              Cancelar
            </button>
            <Button className="primary" carregando={salvando} disabled={!p || aFechar.length + aGuardar.length === 0} onClick={() => p && confirmar(p)} data-testid="fechamento-confirmar">
              {p && aFechar.length > 0 ? `Fechar e gerar ${aFechar.length} ${plural(aFechar.length, "conta", "contas")}: ${brl(p.total)}` : p && aGuardar.length > 0 ? "Manter o saldo a descontar" : "Nenhuma comissão a fechar"}
            </Button>
          </>
        }
      >
        {pr.isError ? (
          <p role="alert">{msgErroLeitura(pr.error, "Não foi possível montar a prévia.")}</p>
        ) : pr.isLoading || !p ? (
          <Spinner />
        ) : p.vendedores.length === 0 ? (
          <p className="muted">Nenhuma comissão neste período.</p>
        ) : (
          <div data-testid="fechamento-previa" style={{ display: "grid", gap: 12 }}>
            {p.vendedores.map((v) => (
              <section key={v.vendedor_id} className="com-vendedor" data-testid={`previa-${v.nome}`}>
                <header>
                  <div>
                    <h2>{v.nome}</h2>
                    <small className="muted">
                      {SITUACAO[v.situacao]}
                      {v.motivo ? `: ${v.motivo}` : ""}
                    </small>
                  </div>
                  <div className="com-tot">
                    <span>
                      Vendas <b className="num">{brl(v.bruto)}</b>
                    </span>
                    <span>
                      Estornos <b className="num com-neg">{brl(v.estornos)}</b>
                    </span>
                    {Number(v.saldo_anterior) > 0 && (
                      <span>
                        Saldo anterior <b className="num com-neg">{brl(v.saldo_anterior)}</b>
                      </span>
                    )}
                    <span>
                      A pagar <b className="num">{brl(v.total)}</b>
                    </span>
                  </div>
                </header>
                {v.avisos.map((a) => (
                  <small key={a} className="muted" role="note" data-testid="previa-aviso">
                    Atenção: {a}
                  </small>
                ))}
                {(v.ja_fechadas > 0 || v.tardias > 0) && (
                  <small className="muted">
                    {v.ja_fechadas > 0 ? `${v.ja_fechadas} ${plural(v.ja_fechadas, "venda já fechada não foi incluída", "vendas já fechadas não foram incluídas")}. ` : ""}
                    {v.tardias > 0 ? `${v.tardias} ${plural(v.tardias, "venda ou devolução de período já fechado entra", "vendas ou devoluções de período já fechado entram")} aqui.` : ""}
                  </small>
                )}
              </section>
            ))}
          </div>
        )}
      </Modal>
      {node}
    </>
  );
}
