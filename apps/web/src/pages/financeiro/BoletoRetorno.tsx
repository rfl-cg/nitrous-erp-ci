import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { ErroApoio, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { ArrowLeft, CheckCircle, CloudArrowUp } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { brl, contagem, dataHoraBR, plural } from "../../lib/format";
import { AreaDeSoltar } from "../../ui/AreaDeSoltar";
import { Empty, Field, Select, Spinner, ThAcoes } from "../../ui/ui";
import { AvisoHomologacao, BancosCompativeis, ComoFunciona } from "./boletoComum";
import { dataBRd, FinTabs, OQUE } from "./comum";
import { n2 } from "../../lib/numeros";
import { diferencaRetorno, edicaoInicialRetorno, FORMATOS_RETORNO, OCORRENCIA_RETORNO, RESULTADO_RETORNO, useBoletoRetorno } from "./boletosRegras";

const BoletoRetornoCelular = lazy(() => import("./celular/BoletoRetornoCelular"));

export function BoletoRetorno() {
  return <VistaPorModo celular={<BoletoRetornoCelular />} mesa={<BoletoRetornoDeMesa />} />;
}

function BoletoRetornoDeMesa() {
  const r = useBoletoRetorno();

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">
            <Link to="/financeiro/boletos" className="back">
              <ArrowLeft className="ic sm" /> Boletos emitidos
            </Link>
          </div>
          <h1>Importar retorno</h1>
          <div className="sub">Arquivo devolvido pelo banco com as ocorrências dos boletos.</div>
        </div>
      </div>
      <FinTabs />
      <div className="bol-pagina">
        <div>
          {!r.ret && (
            <>
              <section className="fsec reveal">
                <header>
                  <h2>Envie o arquivo de retorno do banco</h2>
                  <p>Selecione a forma de pagamento dos boletos e o arquivo gerado pelo banco.</p>
                </header>
                <ErroApoio consultas={[[r.formas.consulta, OQUE.formas]]} />
                <div className="fgrid g4">
                  <Field label="Forma de pagamento" req error={r.erros.forma}>
                    <Select
                      value={r.forma}
                      onChange={(e) => r.setForma(e.target.value)}
                      placeholder="Selecione"
                      options={r.formas.data.map((f) => ({ value: f.id, label: f.nome }))}
                      data-testid="retorno-forma"
                    />
                  </Field>
                </div>
                <AreaDeSoltar
                  className="dropzone"
                  classeSobre="over"
                  style={{ marginTop: 14 }}
                  aceita={FORMATOS_RETORNO}
                  onArquivos={(f) => r.setArquivo(f[0] ?? null)}
                  testidArquivo="retorno-arquivo"
                >
                  <CloudArrowUp className="ic" style={{ width: 28, height: 28 }} />
                  <div>
                    <b>{r.arquivo ? r.arquivo.name : "Solte o arquivo aqui ou clique para selecionar"}</b>
                    <small>Formatos aceitos: .RET, .TXT, .CRT, .SAI, .RST, .CED, .R02 e .R03</small>
                  </div>
                </AreaDeSoltar>
                {r.erros.arquivo && (
                  <small className="err" role="alert" data-testid="retorno-erro">
                    {r.erros.arquivo}
                  </small>
                )}
                <div className="acts" style={{ display: "flex", gap: 8, justifyContent: "flex-end", marginTop: 12 }}>
                  <Link to="/financeiro/boletos" className="btn ghost">
                    Cancelar
                  </Link>
                  <button className="btn primary" onClick={() => void r.carregar()} disabled={r.ocupado} data-testid="retorno-carregar">
                    Carregar
                  </button>
                </div>
              </section>
              <HistoricoRetornos historico={r.historico} onAbrir={r.abrirPorId} />
            </>
          )}

          {r.ret && (
            <section className="fsec reveal bol-conf" data-testid="retorno-conferencia">
              <header>
                <h2>{r.concluido ? "Retorno processado" : "Confira e dê baixa"}</h2>
                <p>
                  Arquivo {r.ret.arquivo_nome} · {r.ret.banco_nome} {r.ret.formato.replace("cnab", "CNAB ")} · {r.ret.ocorrencias} {plural(r.ret.ocorrencias, "ocorrência", "ocorrências")}
                  {r.ret.data_arquivo ? ` · gerado em ${dataBRd(r.ret.data_arquivo)}` : ""}. Revise data, tarifa, juros e desconto de cada boleto pago e baixe todos de uma só vez.
                </p>
              </header>
              <AvisoHomologacao texto={r.ret.aviso} />
              <div className="table-wrap">
                <table aria-label={r.concluido ? "Retorno processado" : "Confira e dê baixa"}>
                  <thead>
                    <tr>
                      <ThAcoes style={{ width: 36 }} rotulo="Selecionar" />
                      <th>Boleto</th>
                      <th>Cliente</th>
                      <th>Venc.</th>
                      <th className="r">Valor</th>
                      <th>Ocorrência</th>
                      <th>Pago em</th>
                      <th className="r">Juros</th>
                      <th className="r">Desconto</th>
                      <th className="r">Tarifa</th>
                      <th className="r">Diferença</th>
                      <th>Resultado</th>
                    </tr>
                  </thead>
                  <tbody>
                    {r.itens.map((l) => {
                      const e = r.ed[l.id] ?? edicaoInicialRetorno(l);
                      const pode = l.acao === "baixar" && !r.concluido;
                      const dif = diferencaRetorno(l, e);
                      const oc = OCORRENCIA_RETORNO[l.tipo] ?? OCORRENCIA_RETORNO.outra;
                      return (
                        <tr key={l.id} data-testid="linha-retorno" data-tipo={l.tipo}>
                          <td>
                            <input
                              type="checkbox"
                              disabled={!pode}
                              checked={!!e.baixar && pode}
                              onChange={(x) => r.mudar(l.id, { baixar: x.target.checked })}
                              aria-label={`Baixar boleto ${l.boleto_nosso_numero || l.nosso_numero}`}
                            />
                          </td>
                          <td className="mono">{l.boleto_nosso_numero || l.nosso_numero}</td>
                          <td>
                            {l.cliente || <span className="muted">—</span>}
                            {l.lancamento_numero > 0 && <small className="muted"> · recebimento nº {l.lancamento_numero}</small>}
                          </td>
                          <td className="num">{dataBRd(l.vencimento)}</td>
                          <td className="r num">{brl(l.valor_titulo)}</td>
                          <td>
                            <span className={`status sit-${oc.cor}`}>{oc.rotulo}</span>
                            {l.motivo && (
                              <small className="muted" style={{ display: "block" }}>
                                {l.motivo}
                              </small>
                            )}
                          </td>
                          <td>{pode ? <input className="cell data" type="date" value={e.data} onChange={(x) => r.mudar(l.id, { data: x.target.value })} aria-label="Pago em" /> : l.tipo === "liquidada" ? dataBRd(l.data_ocorrencia) : "—"}</td>
                          <td className="r">{pode ? <input className="cell" inputMode="decimal" value={e.juros} onChange={(x) => r.mudar(l.id, { juros: x.target.value })} aria-label="Juros" /> : l.tipo === "liquidada" ? brl(l.juros) : "—"}</td>
                          <td className="r">{pode ? <input className="cell" inputMode="decimal" value={e.desconto} onChange={(x) => r.mudar(l.id, { desconto: x.target.value })} aria-label="Desconto" /> : l.tipo === "liquidada" ? brl(l.desconto) : "—"}</td>
                          <td className="r">{pode ? <input className="cell" inputMode="decimal" value={e.tarifa} onChange={(x) => r.mudar(l.id, { tarifa: x.target.value })} aria-label="Tarifa" /> : l.tipo === "liquidada" ? brl(l.tarifa) : "—"}</td>
                          <td className={`r num ${pode ? (Math.abs(dif) < 0.005 ? "bol-dif-ok" : "bol-dif-mau") : ""}`}>{pode ? n2(dif) : "—"}</td>
                          <td>
                            {l.resultado !== "pendente" ? <b>{RESULTADO_RETORNO[l.resultado]}</b> : l.acao === "atualizar" ? <span className="muted">Atualiza o boleto</span> : <span className="muted">—</span>}
                            {pode && dif <= -0.005 && (
                              <span className="bol-aviso-linha" data-testid="baixa-parcial">
                                Baixa parcial: ficam {brl(-dif)} em aberto
                              </span>
                            )}
                            {(l.mensagem || l.aviso) && <span className="bol-aviso-linha">{l.mensagem || l.aviso}</span>}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
              <div className="bol-tot">
                <span data-testid="retorno-marcados">
                  {r.concluido
                    ? `${contagem(r.ret.baixados, "baixado", "baixados")} · ${r.ret.atualizados} ${plural(r.ret.atualizados, "atualizado", "atualizados")}`
                    : `${r.marcados.length} ${plural(r.marcados.length, "boleto marcado", "boletos marcados")} para baixa`}
                </span>
                {!r.concluido && <b>{brl(r.totalMarcado)}</b>}
              </div>
              {!r.concluido && (
                <ul className="bol-regras">
                  <li>
                    <b>Pago:</b> baixa o recebimento do boleto, com juros, desconto e tarifa informados pelo banco.
                  </li>
                  <li>
                    <b>Pago a menos:</b> é baixa parcial: o boleto fica pago e o restante continua em aberto no recebimento. <b>Pago a mais</b> fica desmarcado até você conferir.
                  </li>
                  <li>
                    <b>Entrada confirmada, rejeitado, baixado e protestado:</b> só atualiza a situação do boleto; não baixa nada.
                  </li>
                  <li>
                    <b>Não encontrado:</b> não é incluído e exibe o aviso.
                  </li>
                </ul>
              )}
              <div className="acts" style={{ display: "flex", gap: 8, justifyContent: "flex-end", marginTop: 12 }}>
                <button className="btn ghost" onClick={() => void r.descartar()} data-testid="retorno-voltar">
                  {r.ret.baixados + r.ret.atualizados > 0 || r.concluido ? "Fechar" : "Descartar"}
                </button>
                {!r.concluido && (
                  <button className="btn primary" disabled={r.ocupado} onClick={() => void r.aplicar()} data-testid="retorno-baixar">
                    <CheckCircle className="ic" />
                    Baixar {r.marcados.length} {plural(r.marcados.length, "boleto", "boletos")}
                  </button>
                )}
              </div>
            </section>
          )}
        </div>
        <ComoFunciona
          titulo="Veja como funciona"
          texto="Do internet banking à baixa dos boletos em três passos."
          passos={[
            ["Gere o arquivo de retorno", "No internet banking, baixe o retorno da cobrança (normalmente .RET)."],
            ["Envie o arquivo aqui", "Selecione a forma de pagamento dos boletos liquidados pelo banco."],
            ["Confira e dê baixa", "Revise data, tarifa, juros e desconto de cada boleto pago e baixe todos de uma só vez."],
          ]}
          nota={
            <>
              <b>Boleto simples</b>, arquivos <b>CNAB 240 e CNAB 400</b>. O mesmo arquivo nunca baixa duas vezes. <BancosCompativeis />
            </>
          }
        />
      </div>
      {r.confirmNode}
    </>
  );
}

function HistoricoRetornos({
  historico,
  onAbrir,
}: {
  historico: ReturnType<typeof useBoletoRetorno>["historico"];
  onAbrir: (id: string) => Promise<void>;
}) {
  const estado = estadoDaLista(historico, !historico.data?.items.length);
  if (estado === "carregando") return <Spinner />;
  if (estado === "erro") {
    return (
      <section className="fsec reveal">
        <header>
          <h2>Retornos importados</h2>
        </header>
        <ErroCarregar q={historico} oque="os retornos importados" />
      </section>
    );
  }
  if (estado === "vazio" || !historico.data) return null;
  return (
    <section className="fsec reveal">
      <header>
        <h2>Retornos importados</h2>
        <p>Abra uma conferência pendente ou consulte o resultado de um retorno.</p>
      </header>
      {historico.data.items.length === 0 ? (
        <Empty title="Nenhum retorno" />
      ) : (
        <TabelaResponsiva
          rotulo="Retornos importados"
          className="table-wrap"
          colunas={[
            { id: "arquivo", label: "Arquivo", prioridade: 1 },
            { id: "forma", label: "Forma de pagamento", prioridade: 2 },
            { id: "importado", label: "Importado em", prioridade: 1 },
            { id: "ocorrencias", label: "Ocorrências", prioridade: 2 },
            { id: "baixados", label: "Baixados", prioridade: 2 },
            { id: "situacao", label: "Situação", prioridade: 1 },
            { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
          ]}
        >
          <table>
            <thead>
              <tr>
                <th>Arquivo</th>
                <th>Forma de pagamento</th>
                <th>Importado em</th>
                <th className="r">Ocorrências</th>
                <th className="r">Baixados</th>
                <th>Situação</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {historico.data.items.map((r) => (
                <tr key={r.id} data-testid="linha-retorno-importado">
                  <td className="mono">{r.arquivo_nome}</td>
                  <td>{r.forma_nome}</td>
                  <td className="num">{dataHoraBR(r.criado_em)}</td>
                  <td className="r num">{r.ocorrencias}</td>
                  <td className="r num">{r.baixados}</td>
                  <td>{r.status === "processado" ? <span className="status sit-verde">Processado</span> : <span className="status sit-amarelo">Em conferência</span>}</td>
                  <td>
                    <button className="btn ghost" onClick={() => void onAbrir(r.id)}>
                      {r.status === "processado" ? "Ver" : "Conferir"}
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
      )}
    </section>
  );
}
