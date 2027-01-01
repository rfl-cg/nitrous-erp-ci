import { ArrowsClockwise, FileCode, FilePdf, FlagCheckered, Truck, UserPlus, Warning, XCircle } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { lazy, Suspense, useEffect, useState } from "react";
import { Link } from "@tanstack/react-router";
import { msgErro } from "../../lib/erro";
import { useEstadoDaTela, VistaPorModo } from "../../lib/estado-da-tela";
import { brl, dataHoraBR, digits } from "../../lib/format";
import { numeroAte } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { UFS as SIGLAS_UF } from "../../lib/uf";
import { useModoUI } from "../../shell/modo-ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroCarregar, erroDoDetalhe } from "../../ui/ErroCarregar";
import { Empty, Field, Modal, Select, Spinner, ThAcoes } from "../../ui/ui";
import { FiscalTabs, Selo } from "./comum";
import "./mdfe.css";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";
import { formatarChaveMdfe, STATUS_MDFE, useAcaoMdfe, useEmitirMdfe, useMdfeLista, type AcaoMdfeTipo, type MDFeDoc } from "./mdfeRegras";

export { STATUS_MDFE };

const UFS = SIGLAS_UF.map((u) => ({ value: u, label: u }));
const MdfeCelular = lazy(() => import("./celular/MdfeCelular"));
const FolhaEmitirMdfeCelular = lazy(() => import("./celular/MdfeCelular").then((m) => ({ default: m.FolhaEmitirMdfeCelular })));

export function AvisoHomologacaoMdfe() {
  return (
    <p className="mdfe-aviso" data-testid="mdfe-homologacao" role="note">
      Somente homologação: os manifestos emitidos aqui não têm valor fiscal. A emissão em produção só é liberada após a homologação com a SEFAZ.
    </p>
  );
}

// ---------- Lista ----------

export function MdfeLista() {
  return <VistaPorModo celular={<MdfeCelular />} mesa={<MdfeListaDeMesa />} />;
}

function MdfeListaDeMesa() {
  const s = useMdfeLista();
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Fiscal</div>
          <h1>MDF-e</h1>
        </div>
        <div className="actions">
          {s.can("fiscal.mdfe.ver") && (
            <button className="btn" onClick={() => s.setNaoEnc(true)} data-testid="mdfe-nao-encerrados-abrir">
              <Warning className="ic" />
              Consultar não encerrados
            </button>
          )}
          <button className="btn" onClick={() => s.setVeiculos(true)} data-testid="mdfe-veiculos-abrir">
            <Truck className="ic" />
            Veículos
          </button>
        </div>
      </div>
      <FiscalTabs />
      <AvisoHomologacaoMdfe />
      <div className="toolbar reveal">
        <CampoBusca
          valor={s.q} aoMudar={s.setQ} rotulo="Buscar MDF-e" placeholder="Número, chave ou placa"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET("/fiscal/mdfe", { params: { query: { ...s.query, q: t, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (d) => ({ titulo: `MDF-e nº ${d.numero}`, detalhe: [d.placa, `${d.uf_inicio} → ${d.uf_fim}`, dataHoraBR(d.emissao)].filter(Boolean).join(" · ") }),
            abrir: (d) => s.setDetalhe(d.id),
          }}
        />
        <Select value={s.status} onChange={(e) => s.setStatus(e.target.value)} placeholder="Todas as situações" options={Object.entries(STATUS_MDFE).map(([value, st]) => ({ value, label: st.nome }))} aria-label="Situação" style={{ width: 200 }} />
      </div>
      <CorpoDaLista q={s.lista} oque="os MDF-e" vazio={s.itens.length === 0 ? <Empty icon={<Truck />} title="Nenhum MDF-e ainda" text="Abra uma carga em Vendas › Entregas e use «Emitir MDF-e» quando ela estiver pronta." /> : null}>
        <div className="table-wrap reveal">
          <table className="mdfe-tab cartoes-cel cartoes-tab" aria-label="MDF-e" data-testid="mdfe-lista">
            <thead>
              <tr>
                <th>MDF-e</th>
                <th>Carga</th>
                <th>Veículo e condutor</th>
                <th>Percurso</th>
                <th className="r">NF-e</th>
                <th className="r">Valor</th>
                <th>Situação</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {s.itens.map((d, k) => (
                <tr key={d.id} style={{ ["--i" as string]: k }} data-testid="mdfe-linha" data-status={d.status}>
                  <td>
                    <button className="link-btn cell-name" onClick={() => s.setDetalhe(d.id)} aria-label={`Ver o MDF-e ${d.numero}`} data-testid="mdfe-ver">
                      <b className="mono">nº {d.numero}</b>
                      <small className="mono mdfe-chave">{d.chave ? formatarChaveMdfe(d.chave) : "sem chave"}</small>
                    </button>
                  </td>
                  <td data-label="Carga">{d.entrega_numero ? `nº ${d.entrega_numero}` : "—"}</td>
                  <td data-label="Veículo e condutor">
                    <div className="cell-name">
                      <b className="mono">{d.placa}</b>
                      <small>{d.condutores.map((c) => c.nome).join(", ")}</small>
                    </div>
                  </td>
                  <td data-label="Percurso">{d.uf_inicio === d.uf_fim ? d.uf_inicio : `${d.uf_inicio} → ${d.uf_fim}`}</td>
                  <td data-label="NF-e" className="r num">{d.qtd_nfe}</td>
                  <td data-label="Valor" className="r num">{brl(d.valor_carga)}</td>
                  <td data-label="Situação">
                    <Selo s={STATUS_MDFE[d.status] ?? { nome: d.status, cor: "cinza" }} />
                    {d.simulado && <span className="pill-t">simulado</span>}
                    {(d.status === "rejeitado" || d.status === "pendente") && d.motivo && <small className="mdfe-motivo">{d.motivo}</small>}
                  </td>
                  <td>
                    <div className="row-act">
                      {d.chave && (
                        <button className="icon-btn" onClick={() => void s.baixar(`/fiscal/mdfe/${d.id}/damdfe`, { falha: "Não foi possível baixar o DAMDFE." })} aria-label={`Baixar o DAMDFE do MDF-e ${d.numero}`} title="DAMDFE (PDF)" data-testid="mdfe-damdfe">
                          <FilePdf className="ic" />
                        </button>
                      )}
                      {d.chave && (
                        <button className="icon-btn" onClick={() => void s.baixar(`/fiscal/mdfe/${d.id}/xml`, { falha: "Não foi possível baixar o XML." })} aria-label={`Baixar o XML do MDF-e ${d.numero}`} title="XML">
                          <FileCode className="ic" />
                        </button>
                      )}
                      {s.editar && (d.status === "pendente" || d.status === "autorizado" || d.status === "rejeitado") && d.chave && (
                        <button className="icon-btn" disabled={s.consultando} onClick={() => void s.consultar(d)} aria-label={`Consultar o MDF-e ${d.numero} na SEFAZ`} title="Consultar na SEFAZ" data-testid="mdfe-consultar">
                          <ArrowsClockwise className="ic" />
                        </button>
                      )}
                      {s.editar && d.status === "autorizado" && (
                        <>
                          <button className="icon-btn" onClick={() => s.setAcao({ tipo: "condutor", doc: d })} aria-label={`Incluir condutor no MDF-e ${d.numero}`} title="Incluir condutor" data-testid="mdfe-condutor">
                            <UserPlus className="ic" />
                          </button>
                          <button className="icon-btn" onClick={() => s.setAcao({ tipo: "encerrar", doc: d })} aria-label={`Encerrar o MDF-e ${d.numero}`} title="Encerrar" data-testid="mdfe-encerrar">
                            <FlagCheckered className="ic" />
                          </button>
                        </>
                      )}
                      {s.podeCancelar && d.status === "autorizado" && (
                        <button className="icon-btn" onClick={() => s.setAcao({ tipo: "cancelar", doc: d })} aria-label={`Cancelar o MDF-e ${d.numero}`} title="Cancelar" data-testid="mdfe-cancelar">
                          <XCircle className="ic" />
                        </button>
                      )}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </CorpoDaLista>
      {s.detalhe && <DetalheMdfe id={s.detalhe} onFechar={() => s.setDetalhe(null)} />}
      {s.acao && <AcaoMdfe {...s.acao} onFechar={() => s.setAcao(null)} onFeito={() => { s.setAcao(null); void s.invalidar(); }} />}
      {s.veiculos && <VeiculosModal onFechar={() => s.setVeiculos(false)} />}
      {s.naoEnc && <NaoEncerradosModal onFechar={() => s.setNaoEnc(false)} />}
    </>
  );
}

// ---------- Detalhe ----------

function DetalheMdfe({ id, onFechar }: { id: string; onFechar: () => void }) {
  const q = useQuery({ queryKey: ["fiscal-mdfe", id], queryFn: () => api.call(api.client.GET("/fiscal/mdfe/{id}", { params: { path: { id } } })) });
  const d = q.data;
  const porMunicipio = new Map<string, NonNullable<MDFeDoc["itens"]>>();
  for (const it of d?.itens ?? []) porMunicipio.set(`${it.municipio} - ${it.uf}`, [...(porMunicipio.get(`${it.municipio} - ${it.uf}`) ?? []), it]);
  return (
    <Modal open onClose={onFechar} wide title={d ? `MDF-e nº ${d.numero}` : "MDF-e"} footer={<button className="btn" onClick={onFechar}>Fechar</button>}>
      {erroDoDetalhe(q) ? (
        <ErroCarregar q={q} oque="o MDF-e" />
      ) : !d ? (
        <Spinner />
      ) : (
        <div className="mdfe-det" data-testid="mdfe-detalhe">
          <p>
            <Selo s={STATUS_MDFE[d.status] ?? { nome: d.status, cor: "cinza" }} /> {d.simulado && <span className="pill-t">simulado, sem valor fiscal</span>}
          </p>
          {d.chave && <p className="mono mdfe-chave">{formatarChaveMdfe(d.chave)}</p>}
          <dl className="mdfe-dl">
            <div><dt>Protocolo</dt><dd className="mono">{d.protocolo || "—"}</dd></div>
            <div><dt>Emissão</dt><dd>{dataHoraBR(d.emissao)}</dd></div>
            <div><dt>Peso</dt><dd className="num">{numeroAte(Number(d.peso_kg), 3)} kg</dd></div>
            <div><dt>Valor da carga</dt><dd className="num">{brl(d.valor_carga)}</dd></div>
            <div><dt>Veículo</dt><dd className="mono">{[d.placa, ...d.reboques].join(" + ")}</dd></div>
            <div><dt>Condutores</dt><dd>{d.condutores.map((c) => c.nome).join(", ")}</dd></div>
            {d.pode_cancelar_ate && <div><dt>Cancelar até</dt><dd>{dataHoraBR(d.pode_cancelar_ate)}</dd></div>}
          </dl>
          {d.motivo && d.status !== "autorizado" && <p className="mdfe-motivo">{d.motivo}</p>}
          <h3>NF-e por município de descarregamento</h3>
          {[...porMunicipio.entries()].map(([mun, its]) => (
            <div key={mun} className="mdfe-mun">
              <b>{mun}</b>
              {its.map((i) => (
                <small key={i.chave} className="mono mdfe-chave">{formatarChaveMdfe(i.chave)} · {brl(i.valor)}</small>
              ))}
            </div>
          ))}
          {(d.eventos?.length ?? 0) > 0 && (
            <>
              <h3>Eventos</h3>
              <ul className="mdfe-eventos">
                {d.eventos?.map((e) => (
                  <li key={e.id} data-testid="mdfe-evento">
                    <b>{{ "110111": "Cancelamento", "110112": "Encerramento", "110114": "Inclusão de condutor" }[e.tipo]}</b> · {e.aceito ? "registrado" : "recusado"}
                    {e.protocolo ? ` · protocolo ${e.protocolo}` : ""} · {dataHoraBR(e.criado_em)}
                    {!e.aceito && e.motivo ? <small>{e.motivo}</small> : null}
                  </li>
                ))}
              </ul>
            </>
          )}
        </div>
      )}
    </Modal>
  );
}

// ---------- Encerrar, cancelar e incluir condutor ----------

function AcaoMdfe({ tipo, doc, onFechar, onFeito }: { tipo: AcaoMdfeTipo; doc: MDFeDoc; onFechar: () => void; onFeito: () => void }) {
  const a = useAcaoMdfe(tipo, doc, onFeito, onFechar);
  return (
    <>
      <Modal open onClose={a.fechar} title={`${a.titulo} nº ${doc.numero}`}
        footer={<>
          <button className="btn ghost" onClick={a.fechar}>Voltar</button>
          <button className={`btn ${tipo === "cancelar" ? "danger" : "primary"}`} disabled={!a.pronto || a.enviando} onClick={() => void a.enviar()} data-testid="mdfe-acao-confirmar">{a.verbo}</button>
        </>}>
        {tipo === "cancelar" && (
          <Field label="Justificativa" req hint="De 15 a 255 caracteres. O cancelamento é permitido até 24 horas após a autorização.">
            <textarea rows={3} style={{ width: "100%" }} value={a.st.justificativa} onChange={(e) => a.setSt((x) => ({ ...x, justificativa: e.target.value }))} maxLength={255} aria-label="Justificativa" />
          </Field>
        )}
        {tipo === "encerrar" && (
          <>
            <p className="muted" style={{ marginTop: 0 }}>Informa à SEFAZ o encerramento da viagem. Sem a seleção do local, é usado o município da última entrega do manifesto.</p>
            <div className="mdfe-form">
              <Field label="UF do encerramento"><Select value={a.st.uf} onChange={(e) => a.setSt((x) => ({ ...x, uf: e.target.value }))} placeholder="Última entrega" options={UFS} aria-label="UF do encerramento" /></Field>
              <Field label="Município (código IBGE)" hint="7 números">
                <input value={a.st.mun} onChange={(e) => a.setSt((x) => ({ ...x, mun: digits(e.target.value).slice(0, 7) }))} inputMode="numeric" placeholder="Última entrega" aria-label="Município de encerramento" />
              </Field>
            </div>
          </>
        )}
        {tipo === "condutor" && (
          <div className="mdfe-form">
            <Field label="Nome do condutor" req><input value={a.st.nome} onChange={(e) => a.setSt((x) => ({ ...x, nome: e.target.value }))} maxLength={60} aria-label="Nome do condutor" /></Field>
            <Field label="CPF" req><input value={a.st.cpf} onChange={(e) => a.setSt((x) => ({ ...x, cpf: e.target.value }))} inputMode="numeric" maxLength={14} aria-label="CPF do condutor" /></Field>
          </div>
        )}
        {a.st.erro && <p className="mdfe-erro" role="alert" data-testid="mdfe-erro">{a.st.erro}</p>}
      </Modal>
      {a.nodeConfirm}
    </>
  );
}

// ---------- Emitir (a partir da carga) ----------

/** «Emitir MDF-e» da carga de entrega: confere as NF-e, escolhe veículo e condutor e envia. Usado em Vendas › Entregas. */
export function EmitirMdfeModal({ entregaId, onFechar, onEmitido }: { entregaId: string; onFechar: () => void; onEmitido: (d: MDFeDoc) => void }) {
  const celular = useModoUI() === "celular";
  const m = useEmitirMdfe(entregaId, onEmitido, onFechar);
  const { p, st, setSt } = m;
  const porMunicipio = new Map<string, number>();
  for (const n of p?.notas ?? []) porMunicipio.set(`${n.municipio} - ${n.uf}`, (porMunicipio.get(`${n.municipio} - ${n.uf}`) ?? 0) + 1);
  const titulo = p ? `Emitir MDF-e · carga nº ${p.entrega_numero}` : "Emitir MDF-e";

  const corpo = erroDoDetalhe(m.preparo) ? (
    <ErroCarregar q={m.preparo} oque="a carga" />
  ) : !p ? (
    <Spinner />
  ) : (
    <div className="mdfe-emitir" data-testid="mdfe-emitir">
      <AvisoHomologacaoMdfe />
      {p.mdfe_ativo && <p className="mdfe-erro" role="alert">Esta carga já tem um MDF-e pendente ou autorizado. Encerre ou cancele o atual (Fiscal › MDF-e) antes de emitir outro.</p>}
      {p.pendencias.length > 0 && (
        <ul className="mdfe-pend" role="alert" data-testid="mdfe-pendencias">
          {p.pendencias.map((msg) => <li key={msg}>{msg}</li>)}
        </ul>
      )}
      <h3>NF-e da carga</h3>
      <p className="muted" style={{ margin: 0 }}>
        {p.notas.length} NF-e · {brl(p.valor_carga)} · {p.uf_inicio} → {p.uf_fim}
      </p>
      <ul className="mdfe-muns" data-testid="mdfe-municipios">
        {[...porMunicipio.entries()].map(([mun, n]) => <li key={mun}><b>{mun}</b> <span>{n} NF-e</span></li>)}
      </ul>
      <h3>Veículo e condutor</h3>
      <div className="mdfe-form">
        <Field label="Veículo de tração" req>
          <Select value={m.veiculoAtual} onChange={(e) => setSt((a) => ({ ...a, veiculo: e.target.value }))} placeholder={m.tracoes.length ? "Selecione o veículo" : "Nenhum veículo cadastrado"} options={m.tracoes.map((v) => ({ value: v.id, label: `${v.placa}${v.uf ? ` · ${v.uf}` : ""}${v.descricao ? ` · ${v.descricao}` : ""}` }))} aria-label="Veículo de tração" data-testid="mdfe-veiculo" />
        </Field>
        <Field label="Peso total da carga (kg)" req hint={Number(p.peso_kg) > 0 ? "Soma dos itens cadastrados" : "Nenhum item tem peso cadastrado: informe o peso"}>
          <input value={m.pesoAtual} onChange={(e) => setSt((a) => ({ ...a, peso: e.target.value }))} inputMode="decimal" aria-label="Peso total da carga em kg" data-testid="mdfe-peso" />
        </Field>
      </div>
      {m.veic && !m.veic.fiscal_ok && <p className="mdfe-erro" role="alert" data-testid="mdfe-veiculo-incompleto">Complete os dados fiscais do veículo {m.veic.placa} (tara e capacidade em kg).{" "}<button className="link-btn" onClick={() => setSt((a) => ({ ...a, cadastro: true }))}>Abrir o cadastro de veículos</button></p>}
      {m.tracoes.length === 0 && m.can("fiscal.mdfe.emitir") && <button className="btn sm" onClick={() => setSt((a) => ({ ...a, cadastro: true }))}>Cadastrar veículo</button>}
      <Field label={`Percurso entre ${p.uf_inicio} e ${p.uf_fim}`} hint="UFs limítrofes em ordem, separadas por vírgula. Sugestão pelo caminho mais curto; vazio quando as UFs fazem divisa.">
        <input value={m.percursoAtual} onChange={(e) => setSt((a) => ({ ...a, percurso: e.target.value.toUpperCase() }))} aria-label="UFs do percurso" data-testid="mdfe-percurso" />
      </Field>
      {m.rebs.length > 0 && (
        <div className="mdfe-rebs" role="group" aria-label="Reboques">
          {m.rebs.map((v) => (
            <label key={v.id}><input type="checkbox" checked={st.reboques.includes(v.id)} disabled={!st.reboques.includes(v.id) && st.reboques.length >= 3} onChange={(e) => setSt((a) => ({ ...a, reboques: e.target.checked ? [...a.reboques, v.id] : a.reboques.filter((r) => r !== v.id) }))} /> Reboque {v.placa}</label>
          ))}
        </div>
      )}
      <p className="mdfe-cond">
        Condutor: <b>{st.outro ? st.nome || "informe abaixo" : m.nomeCondutor}</b>{!st.outro && m.cpfCondutor ? ` · CPF ${m.cpfCondutor}` : ""}{" "}
        <button className="link-btn" onClick={() => setSt((a) => ({ ...a, outro: !a.outro }))} data-testid="mdfe-outro-condutor">{st.outro ? "Usar o entregador da carga" : "Outro condutor"}</button>
      </p>
      {m.semCpf && <p className="mdfe-erro" role="alert">O entregador não tem CPF no cadastro de funcionários. Informe o CPF no cadastro ou use «Outro condutor».</p>}
      {st.outro && (
        <div className="mdfe-form">
          <Field label="Nome do condutor" req><input value={st.nome} onChange={(e) => setSt((a) => ({ ...a, nome: e.target.value }))} maxLength={60} aria-label="Nome do condutor" /></Field>
          <Field label="CPF" req><input value={st.cpf} onChange={(e) => setSt((a) => ({ ...a, cpf: e.target.value }))} inputMode="numeric" maxLength={14} aria-label="CPF do condutor" /></Field>
        </div>
      )}
      <Field label="Lacres" hint="Opcional. Separe por vírgula."><input value={st.lacres} onChange={(e) => setSt((a) => ({ ...a, lacres: e.target.value }))} aria-label="Lacres" /></Field>
      {st.erro && <p className="mdfe-erro" role="alert" data-testid="mdfe-erro">{st.erro}{/Encerre/.test(st.erro) && <> <Link to="/fiscal/mdfe" className="link-btn">Abrir MDF-e</Link></>}</p>}
    </div>
  );

  return (
    <>
      {celular ? (
        <Suspense fallback={null}>
          <FolhaEmitirMdfeCelular titulo={titulo} sujo={m.sujo} pronto={m.pronto} emitindo={m.emitindo} onFechar={m.fechar} onEmitir={() => void m.emitir()}>
            {corpo}
          </FolhaEmitirMdfeCelular>
        </Suspense>
      ) : (
        <Modal open onClose={m.fechar} wide title={titulo}
          footer={<>
            <button className="btn ghost" onClick={m.fechar}>Cancelar</button>
            <button className="btn primary" disabled={!m.pronto || m.emitindo} onClick={() => void m.emitir()} data-testid="mdfe-emitir-confirmar">{m.emitindo ? "Enviando…" : "Emitir MDF-e"}</button>
          </>}>
          {corpo}
        </Modal>
      )}
      {m.nodeConfirm}
      {st.cadastro && <VeiculosModal onFechar={() => { setSt((a) => ({ ...a, cadastro: false })); void m.preparo.refetch(); }} />}
    </>
  );
}

// ---------- Veículos (o cadastro é o de Vendas › Configurações de vendas › Veículos de entrega) ----------

const VeiculosEntrega = lazy(() => import("../vendas/Auxiliares").then((m) => ({ default: m.VeiculosEntrega })));

function VeiculosModal({ onFechar }: { onFechar: () => void }) {
  return (
    <Modal open onClose={onFechar} wide title="Veículos de entrega" footer={<button className="btn" onClick={onFechar}>Fechar</button>}>
      <div data-testid="mdfe-veiculos">
        <Suspense fallback={<Spinner />}>
          <VeiculosEntrega />
        </Suspense>
      </div>
    </Modal>
  );
}

// ---------- Não encerrados ----------

function NaoEncerradosModal({ onFechar }: { onFechar: () => void }) {
  const q = useQuery({ queryKey: ["fiscal-mdfe-nao-encerrados"], queryFn: () => api.call(api.client.GET("/fiscal/mdfe/nao-encerrados", { params: { query: {} } })), staleTime: 0 });
  return (
    <Modal open onClose={onFechar} title="MDF-e sem encerramento na SEFAZ" footer={<button className="btn" onClick={onFechar}>Fechar</button>}>
      <div data-testid="mdfe-nao-encerrados">
        {q.isLoading ? <Spinner /> : q.isError || !q.data ? <p className="mdfe-erro" role="alert">{msgErro(q.error, "Não foi possível consultar a SEFAZ.")}</p> : (
          <>
            <p className="muted" style={{ marginTop: 0 }}>{q.data.aviso}</p>
            <ul className="mdfe-eventos">
              {q.data.itens.map((i) => (
                <li key={i.chave}><span className="mono mdfe-chave">{formatarChaveMdfe(i.chave)}</span>{i.local_numero ? <small>MDF-e nº {i.local_numero} do Nitrous · placa {i.placa}. Use «Encerrar» na lista.</small> : <small>Não emitido pelo Nitrous.</small>}</li>
              ))}
            </ul>
          </>
        )}
      </div>
    </Modal>
  );
}

// ---------- Bloco na carga ----------

/** Situação do MDF-e da carga e o botão «Emitir MDF-e», no detalhe da carga de entrega (Vendas › Entregas). */
export function MdfeDaCarga({ cargaId, status }: { cargaId: string; status: string }) {
  const can = useCan();
  const [emitir, setEmitir] = useEstadoDaTela(`mdfe-carga:${cargaId}:emitir`, false);
  // Ao girar o aparelho, o detalhe da carga e esta janela remontam juntos, e a pilha de janelas registra o filho antes do pai: a janela
  // ficaria atrás do detalhe. Montada na passagem seguinte, ela entra por cima.
  const [detalheMontado, setDetalheMontado] = useState(false);
  useEffect(() => setDetalheMontado(true), []);
  const lista = useQuery({
    queryKey: ["fiscal-mdfe", { entrega: cargaId }],
    queryFn: () => api.call(api.client.GET("/fiscal/mdfe", { params: { query: { entrega_id: cargaId, per_page: 5 } } })),
    enabled: can("fiscal.mdfe.ver"),
  });
  if (!can("fiscal.mdfe.ver")) return null;
  const ultimo = lista.data?.items[0];
  const ativo = ultimo && (ultimo.status === "autorizado" || ultimo.status === "pendente");
  const podeEmitir = can("fiscal.mdfe.emitir") && (status === "pronta" || status === "em_rota") && !ativo;
  return (
    <section className="mdfe-carga" data-testid="mdfe-carga" aria-label="MDF-e da carga">
      <div>
        <b>MDF-e</b>{" "}
        {ultimo ? <><Selo s={STATUS_MDFE[ultimo.status] ?? { nome: ultimo.status, cor: "cinza" }} /> <small>nº {ultimo.numero} · {ultimo.placa}</small></> : lista.isError ? <small role="alert">não foi possível consultar o MDF-e da carga</small> : <small className="muted">ainda não emitido</small>}
      </div>
      {podeEmitir && <button className="btn sm" onClick={() => setEmitir(true)} data-testid="mdfe-emitir-abrir"><Truck className="ic" />Emitir MDF-e</button>}
      {emitir && detalheMontado && <EmitirMdfeModal entregaId={cargaId} onFechar={() => setEmitir(false)} onEmitido={() => { setEmitir(false); void lista.refetch(); }} />}
    </section>
  );
}
