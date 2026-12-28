import { msgErroSimples, msgErroLeitura } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { ArrowCounterClockwise, HandCoins, LockKey } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { brl, plural } from "../../lib/format";
import { fmtData } from "../../lib/datas";
import { api, useCan } from "../../lib/session";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Button, Empty, Modal, Spinner, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { dataBRd, periodoDoMes, VendasTabs } from "./comum";
import { useFuncionarios } from "../../lib/listas-apoio";
import { FiltroPeriodoVendedor } from "./FiltroPeriodoVendedor";

type Previa = Schemas["PreviaFechamento"];
type Fechamento = Schemas["FechamentoComissao"];

const PAGAMENTO = { em_aberto: "A pagar", parcial: "Pago em parte", pago: "Pago", cancelado: "Cancelada" } as const;
const SITUACAO = { fechar: "Gera conta a pagar", sem_saldo: "Sem saldo", ja_fechado: "Já fechado", vazio: "Nenhuma comissão a fechar" } as const;

/** Vendas › Comissões › Fechamentos (COMIS-01): fecha o período (prévia, uma conta a pagar por vendedor) e lista/desfaz os fechamentos. */
export function ComissoesFechamentos() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const passado = periodoDoMes(-1);
  const [f, setF] = useState({ de: passado.de, ate: passado.ate, vendedor: "" });
  const [previa, setPrevia] = useState(false);
  const [salvando, setSalvando] = useState(false);
  const fechar = can("vendas.comissoes.fechar");
  const todos = can("vendas.comissoes.todos");

  const funcionarios = useFuncionarios({ enabled: todos && can("cadastros.funcionarios.ver") });
  const lista = useQuery({
    queryKey: ["/vendas/comissoes/fechamentos"],
    queryFn: () => api.call(api.client.GET("/vendas/comissoes/fechamentos", { params: { query: { situacao: "todos" } } })),
  });
  const pr = useQuery({
    queryKey: ["/vendas/comissoes/fechamento/previa", f],
    queryFn: () => api.call(api.client.GET("/vendas/comissoes/fechamento/previa", { params: { query: { de: f.de, ate: f.ate, vendedor_id: f.vendedor || undefined } } })),
    enabled: previa && fechar,
    gcTime: 0,
  });

  // a prévia também: sem isso, reabrir mostra o vendedor como «Vira conta a pagar» logo depois de fechar (ou «Já fechado» depois de desfazer)
  const recarregar = () => {
    for (const k of ["/vendas/comissoes/fechamentos", "/vendas/comissoes/fechamento/previa", "/vendas/comissoes"]) qc.invalidateQueries({ queryKey: [k] });
  };

  const confirmar = async (p: Previa) => {
    setSalvando(true);
    try {
      const ids = p.vendedores.filter((v) => v.situacao === "fechar" || (v.situacao === "sem_saldo" && (v.vendas.length > 0 || v.devolucoes.length > 0))).map((v) => v.vendedor_id);
      const r = await api.call(api.client.POST("/vendas/comissoes/fechamento", { body: { de: f.de, ate: f.ate, vendedor_ids: ids } }));
      recarregar();
      setPrevia(false);
      toast(r.fechamentos.length > 0 ? `${r.fechamentos.length} ${plural(r.fechamentos.length, "conta a pagar gerada", "contas a pagar geradas")}: ${brl(r.total)}` : `${r.saldos_gerados} ${plural(r.saldos_gerados, "saldo a descontar registrado", "saldos a descontar registrados")} para o próximo fechamento`);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível fechar as comissões"), "erro");
    } finally {
      setSalvando(false);
    }
  };

  const desfazer = async (x: Fechamento) => {
    if (!(await confirm(`Desfazer o fechamento de ${x.vendedor_nome}?`, `A conta a pagar nº ${x.lancamento_numero} (${brl(x.total)}) será cancelada e as vendas poderão ser fechadas novamente. Nada é excluído.`, "Desfazer fechamento", true))) return;
    try {
      await api.call(api.client.POST("/vendas/comissoes/fechamentos/{id}/desfazer", { params: { path: { id: x.id } } }));
      recarregar();
      toast("Fechamento desfeito");
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível desfazer"), "erro");
    }
  };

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
