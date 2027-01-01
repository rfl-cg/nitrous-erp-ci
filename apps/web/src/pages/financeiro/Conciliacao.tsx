import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { ArrowsClockwise, CreditCard, Eye, Funnel, Link as LinkIcon, UploadSimple, Warning } from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { brl, plural } from "../../lib/format";
import { Empty, Field, Input, Modal, Motivo, Select, Spinner, ThAcoes } from "../../ui/ui";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio } from "../../ui/ErroCarregar";
import { LinkLinha } from "../../ui/LinkLinha";
import { dataBRd, FinTabs, OQUE, useFinContas } from "./comum";
import { BotoesPagina } from "../../ui/Paginacao";
import {
  OPEN_FINANCE_MOTIVO,
  SITUACAO_EXTRATO,
  useConciliacaoListaEstado,
  useExtratosListaQuery,
  useImportarExtrato,
  type Extrato,
  type PreviaExtrato,
} from "./conciliacao-regras";

const ConciliacaoListaCelular = lazy(() => import("./celular/ConciliacaoListaCelular"));

export type { Extrato, PreviaExtrato };

export function ImportarExtratoModal({ onClose, abertura = 0, escopo = "conc" }: { onClose: () => void; abertura?: number; escopo?: string }) {
  const contas = useFinContas();
  const imp = useImportarExtrato(contas.data?.items ?? [], onClose, abertura, escopo);
  const fechar = () => {
    imp.limpar();
    onClose();
  };

  return (
    <Modal
      open
      onClose={fechar}
      title="Importar extrato bancário"
      footer={
        <>
          <button className="btn ghost" onClick={fechar}>
            Cancelar
          </button>
          <button className="btn primary" onClick={() => void imp.importar()} disabled={imp.enviando || imp.lendo || !imp.previa || imp.previa.novas === 0} data-testid="extrato-importar">
            {imp.previa && imp.previa.novas > 0 ? `Importar ${imp.previa.novas} ${plural(imp.previa.novas, "linha", "linhas")}` : "Importar"}
          </button>
        </>
      }
    >
      <p style={{ margin: "0 0 12px", color: "var(--text-2)" }}>O arquivo é lido aqui e nada é salvo até a confirmação. Formato aceito: .OFX (baixe no internet banking do seu banco).</p>
      <ErroApoio consultas={[[contas, OQUE.contas]]} />
      <div className="fgrid g2">
        <Field label="Conta bancária" req>
          <Select value={imp.contaId} onChange={(e) => imp.setConta(e.target.value)} options={imp.opcoes.map((c) => ({ value: c.id, label: c.nome }))} data-testid="extrato-conta" />
        </Field>
        <Field label="Arquivo .OFX" req>
          <input type="file" accept=".ofx,.OFX,application/x-ofx,text/plain" onChange={(e) => imp.setArquivo(e.target.files?.[0] ?? null)} data-testid="extrato-arquivo" />
        </Field>
      </div>
      {imp.lendo && (
        <p style={{ display: "flex", gap: 8, alignItems: "center", color: "var(--text-2)" }}>
          <Spinner /> Lendo o arquivo…
        </p>
      )}
      {imp.erro && (
        <div className="note warn" role="alert" data-testid="extrato-erro">
          <Warning className="ic" />
          <div>{imp.erro}</div>
        </div>
      )}
      {imp.previa && (
        <div className="conc-previa" data-testid="extrato-previa">
          <dl>
            <div>
              <dt>Período</dt>
              <dd className="num">
                {dataBRd(imp.previa.periodo_inicio)} a {dataBRd(imp.previa.periodo_fim)}
              </dd>
            </div>
            <div>
              <dt>Linhas no arquivo</dt>
              <dd className="num">{imp.previa.linhas}</dd>
            </div>
            <div>
              <dt>Novas</dt>
              <dd className="num">
                <b>{imp.previa.novas}</b>
              </dd>
            </div>
            <div>
              <dt>Já importadas</dt>
              <dd className="num">{imp.previa.ja_importadas}</dd>
            </div>
            <div>
              <dt>Entradas novas</dt>
              <dd className="num v-in">{brl(imp.previa.creditos)}</dd>
            </div>
            <div>
              <dt>Saídas novas</dt>
              <dd className="num v-out">{brl(imp.previa.debitos)}</dd>
            </div>
            {imp.previa.saldo_final !== "" && (
              <div>
                <dt>Saldo final do banco</dt>
                <dd className="num">
                  {brl(imp.previa.saldo_final)}
                  {imp.previa.saldo_data && <small className="muted"> em {dataBRd(imp.previa.saldo_data)}</small>}
                </dd>
              </div>
            )}
            {imp.previa.banco && (
              <div>
                <dt>Instituição</dt>
                <dd>{imp.previa.banco}</dd>
              </div>
            )}
          </dl>
          {imp.previa.avisos.map((a) => (
            <div className="note warn" key={a}>
              <Warning className="ic" />
              <div>{a}</div>
            </div>
          ))}
          {imp.previa.novas === 0 && <p className="muted">Todas as linhas deste arquivo já estão importadas nesta conta. Nada será duplicado.</p>}
        </div>
      )}
    </Modal>
  );
}

export function ConciliacaoLista() {
  return <VistaPorModo celular={<ConciliacaoListaCelular />} mesa={<ConciliacaoListaMesa />} />;
}

function ConciliacaoListaMesa() {
  const nav = useNavigate();
  const s = useConciliacaoListaEstado();
  const contas = useFinContas();
  const lista = useExtratosListaQuery(s.filtro, s.registrosPorPagina);
  const itens = lista.data?.items ?? [];

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Conciliação bancária</h1>
        </div>
        <div className="actions">
          <Link to="/financeiro/conciliacao/cartoes" className="btn" data-testid="ir-cartoes">
            <CreditCard className="ic" />
            Conciliação de cartões
          </Link>
          <button className="btn" disabled title={OPEN_FINANCE_MOTIVO} aria-describedby="open-finance-motivo" data-testid="open-finance">
            <LinkIcon className="ic" />
            Configurar Open Finance
          </button>
          <Motivo id="open-finance-motivo">{OPEN_FINANCE_MOTIVO}</Motivo>
          <button className="btn ghost" onClick={() => s.setBusca(!s.busca)} aria-expanded={s.busca} aria-label="Busca avançada">
            <Funnel className="ic" />
          </button>
          <button className="btn primary" onClick={() => s.setImportar(true)} data-testid="importar-extrato">
            <UploadSimple className="ic" />
            Importar extrato bancário
          </button>
        </div>
      </div>
      <FinTabs />
      <div className="fin-banner reveal">
        <ArrowsClockwise className="ic" />
        <div>
          <b>Cada extrato importado vira uma conciliação:</b> o sistema concilia os lançamentos do banco com as contas a pagar e a receber, pelas regras de cada conta bancária.
        </div>
      </div>
      {s.busca && (
        <section className="fin-busca reveal">
          <ErroApoio consultas={[[contas, OQUE.contas]]} />
          <div className="fgrid g4">
            <Field label="Conta bancária">
              <Select value={s.conta} onChange={(e) => s.setConta(e.target.value)} placeholder="Todas as contas" options={(contas.data?.items ?? []).map((c) => ({ value: c.id, label: c.nome }))} />
            </Field>
            <Field label="Situação">
              <Select value={s.situacao} onChange={(e) => s.setSituacao(e.target.value)} options={[...SITUACAO_EXTRATO]} />
            </Field>
            <Field label="Período de">
              <Input type="date" value={s.de} onChange={(e) => s.setDe(e.target.value)} />
            </Field>
            <Field label="até">
              <Input type="date" value={s.ate} onChange={(e) => s.setAte(e.target.value)} />
            </Field>
          </div>
          <div className="acts">
            <button className="btn ghost" onClick={s.limparFiltros}>
              Limpar
            </button>
          </div>
        </section>
      )}
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="as conciliações"
        vazio={
          itens.length === 0 ? (
            <Empty
              icon={<ArrowsClockwise className="ic" />}
              title={s.filtrado ? "Nenhuma conciliação com esse filtro" : "Nenhuma conciliação registrada"}
              text={s.filtrado ? "Limpe a busca para ver todos os extratos." : "Importe um extrato .OFX para o sistema conciliar os lançamentos do banco com o seu financeiro."}
              action={
                !s.filtrado && (
                  <button className="btn primary" onClick={() => s.setImportar(true)}>
                    <UploadSimple className="ic" />
                    Importar extrato bancário
                  </button>
                )
              }
            />
          ) : null
        }
      >
        <>
          <TabelaResponsiva
            rotulo="Conciliação bancária"
            className="table-wrap reveal"
            colunas={[
              { id: "conta", label: "Conta bancária", prioridade: 1 },
              { id: "extrato", label: "Extrato", prioridade: 1 },
              { id: "linhas", label: "Linhas", prioridade: 2 },
              { id: "resolvidas", label: "Resolvidas", prioridade: 2 },
              { id: "situacao", label: "Situação", prioridade: 1 },
              { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
            ]}
          >
            <table>
              <thead>
                <tr>
                  <th>Conta bancária</th>
                  <th>Extrato</th>
                  <th className="r">Linhas</th>
                  <th className="r">Resolvidas</th>
                  <th>Situação</th>
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {itens.map((x, k) => (
                  <tr
                    key={x.id}
                    style={{ ["--i" as string]: k }}
                    {...linhaClicavel(() => nav({ to: "/financeiro/conciliacao/$id", params: { id: x.id } }), { href: `/financeiro/conciliacao/${x.id}` })}
                    data-testid="linha-extrato"
                  >
                    <td>
                      <div className="cell-name">
                        <b>
                          <LinkLinha href={`/financeiro/conciliacao/${x.id}`}>{x.conta_nome}</LinkLinha>
                        </b>
                        <small>{x.arquivo_nome}</small>
                      </div>
                    </td>
                    <td className="num">
                      {dataBRd(x.periodo_inicio)} a {dataBRd(x.periodo_fim)}
                    </td>
                    <td className="r num">{x.linhas}</td>
                    <td className="r num">
                      {x.conciliadas + x.ignoradas} <span className="muted">de {x.linhas}</span>
                    </td>
                    <td>
                      <span className={`status ${x.situacao === "concluida" ? "sit-verde" : "sit-amarelo"}`}>{x.situacao === "concluida" ? "Concluída" : "Em andamento"}</span>
                    </td>
                    <td>
                      <div className="row-act show">
                        <button
                          className="btn"
                          style={{ height: 28 }}
                          onClick={(e) => {
                            e.stopPropagation();
                            void nav({ to: "/financeiro/conciliacao/$id", params: { id: x.id } });
                          }}
                        >
                          {x.situacao === "concluida" ? (
                            <>
                              <Eye className="ic" /> Ver
                            </>
                          ) : (
                            "Conferir"
                          )}
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
          <div className="tbl-foot">
            <span>Registros · {lista.data?.total ?? 0} no total</span>
            <div className="actions">
              <BotoesPagina pagina={s.page} total={lista.data?.total} tamanho={s.registrosPorPagina} paginar={s.setPage} botaoClasse="btn ghost" meio={<span>Página {s.page}</span>} />
            </div>
          </div>
        </>
      </CorpoDaLista>
      {s.importar && <ImportarExtratoModal onClose={() => s.setImportar(false)} abertura={s.importarAb} escopo="conc" />}
    </>
  );
}
