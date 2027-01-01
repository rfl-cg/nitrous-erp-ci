// MDF-e no celular (CEL-15B): lista, tela de detalhe com CamadaDetalhe antes das folhas, e folhas para ações/emissão/veículos/não encerrados.
import { ArrowsClockwise, DotsThreeVertical, FileCode, FilePdf, FlagCheckered, Truck, UserPlus, Warning, XCircle } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { lazy, Suspense, type ReactNode } from "react";
import { msgErro } from "../../../lib/erro";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, dataHoraBR, digits } from "../../../lib/format";
import { numeroAte } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { api } from "../../../lib/session";
import { UFS as SIGLAS_UF } from "../../../lib/uf";
import { RodapeTarefa, type AcaoPrincipal, type AcaoSecundaria } from "../../../ui/celular/Barra";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { Folha, FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import type { Tom } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { ErroCarregar, erroDoDetalhe } from "../../../ui/ErroCarregar";
import { Button, Empty, Field, Select, Spinner } from "../../../ui/ui";
import { formatarChaveMdfe, STATUS_MDFE, useAcaoMdfe, useMdfeLista, type AcaoMdfeTipo, type MDFeDoc } from "../mdfeRegras";
import { CamadaDetalhe, EstadoSemConexao15B, TravaDeEnvio } from "./comum-15b";
import "./cel-15b.css";

const UFS = SIGLAS_UF.map((u) => ({ value: u, label: u }));
const VeiculosEntrega = lazy(() => import("../../vendas/Auxiliares").then((m) => ({ default: m.VeiculosEntrega })));

const TOM_MDFE: Record<string, Tom> = {
  pendente: "aviso",
  autorizado: "sucesso",
  rejeitado: "aviso",
  encerrado: "info",
  cancelado: "perigo",
};

function FolhaAcaoMdfe({ tipo, doc, onFechar, onFeito }: { tipo: AcaoMdfeTipo; doc: MDFeDoc; onFechar: () => void; onFeito: () => void }) {
  const a = useAcaoMdfe(tipo, doc, onFeito, onFechar);
  const pergunta = useFecharComPergunta(a.sujo && !a.enviando, a.fechar);
  const fechar = () => {
    if (!a.enviando) pergunta.pedir();
  };
  return (
    <>
      <Folha
        aberta
        titulo={`${a.titulo} nº ${doc.numero}`}
        onFechar={fechar}
        rodape={
          <div className="f15b-acoes" style={{ width: "100%" }}>
            <Button type="button" className="cel-bt alto" disabled={a.enviando} onClick={fechar}>Voltar</Button>
            <Button
              type="button"
              className={`cel-bt alto ${tipo === "cancelar" ? "danger" : "primary"}`}
              carregando={a.enviando}
              disabled={!a.pronto || a.enviando}
              onClick={() => void a.enviar()}
              data-testid="mdfe-acao-confirmar"
            >
              {a.verbo}
            </Button>
          </div>
        }
      >
        <span ref={pergunta.ref} hidden />
        <div className="f15b-folha f15b-form">
          <TravaDeEnvio enviando={a.enviando} />
          {tipo === "cancelar" && (
            <Field label="Justificativa" req hint="De 15 a 255 caracteres. O cancelamento é permitido até 24 horas após a autorização.">
              <textarea rows={3} value={a.st.justificativa} onChange={(e) => a.setSt((x) => ({ ...x, justificativa: e.target.value }))} maxLength={255} aria-label="Justificativa" />
            </Field>
          )}
          {tipo === "encerrar" && (
            <>
              <p className="f15b-mudo">Informa à SEFAZ o encerramento da viagem. Sem a seleção do local, é usado o município da última entrega do manifesto.</p>
              <Field label="UF do encerramento">
                <Select value={a.st.uf} onChange={(e) => a.setSt((x) => ({ ...x, uf: e.target.value }))} placeholder="Última entrega" options={UFS} aria-label="UF do encerramento" />
              </Field>
              <Field label="Município (código IBGE)" hint="7 números">
                <input value={a.st.mun} onChange={(e) => a.setSt((x) => ({ ...x, mun: digits(e.target.value).slice(0, 7) }))} inputMode="numeric" placeholder="Última entrega" aria-label="Município de encerramento" />
              </Field>
            </>
          )}
          {tipo === "condutor" && (
            <>
              <Field label="Nome do condutor" req>
                <input value={a.st.nome} onChange={(e) => a.setSt((x) => ({ ...x, nome: e.target.value }))} maxLength={60} aria-label="Nome do condutor" />
              </Field>
              <Field label="CPF" req>
                <input value={a.st.cpf} onChange={(e) => a.setSt((x) => ({ ...x, cpf: e.target.value }))} inputMode="numeric" maxLength={14} aria-label="CPF do condutor" />
              </Field>
            </>
          )}
          {a.st.erro && <p className="f15b-erro" role="alert" data-testid="mdfe-erro">{a.st.erro}</p>}
        </div>
      </Folha>
      {pergunta.node}
      {a.nodeConfirm}
    </>
  );
}

function DetalheMdfeCelular({
  id, s, onFechar,
}: {
  id: string;
  s: ReturnType<typeof useMdfeLista>;
  onFechar: () => void;
}) {
  const [maisDetalhe, setMaisDetalhe] = useEstadoDaTela(`mdfe-det:${id}:mais`, false);
  const q = useQuery({ queryKey: ["fiscal-mdfe", id], queryFn: () => api.call(api.client.GET("/fiscal/mdfe/{id}", { params: { path: { id } } })) });
  const d = q.data;
  const porMunicipio = new Map<string, NonNullable<MDFeDoc["itens"]>>();
  for (const it of d?.itens ?? []) {
    const k = `${it.municipio} - ${it.uf}`;
    porMunicipio.set(k, [...(porMunicipio.get(k) ?? []), it]);
  }

  let principal: AcaoPrincipal | null = null;
  let secundaria: AcaoSecundaria | undefined;
  if (d) {
    if (s.editar && d.status === "autorizado") {
      principal = {
        id: `mdfe-encerrar-${d.id}`,
        rotulo: "Encerrar MDF-e",
        icone: FlagCheckered,
        aoTocar: () => s.setAcao({ tipo: "encerrar", doc: d }),
        testid: "mdfe-encerrar",
      };
      if (d.chave) {
        secundaria = {
          rotulo: "DAMDFE",
          icone: FilePdf,
          aoTocar: () => void s.baixar(`/fiscal/mdfe/${d.id}/damdfe`, { falha: "Não foi possível baixar o DAMDFE." }),
          testid: "mdfe-damdfe",
        };
      }
    } else if (d.chave) {
      principal = {
        id: `mdfe-damdfe-${d.id}`,
        rotulo: "Baixar DAMDFE",
        icone: FilePdf,
        carregando: s.baixando,
        aoTocar: () => void s.baixar(`/fiscal/mdfe/${d.id}/damdfe`, { falha: "Não foi possível baixar o DAMDFE." }),
        testid: "mdfe-damdfe",
      };
    }
  }

  const acoesDetalhe: AcaoDaFolha[] = d
    ? [
        ...(d.chave ? [{ rotulo: "Baixar DAMDFE (PDF)", icone: FilePdf, aoTocar: () => void s.baixar(`/fiscal/mdfe/${d.id}/damdfe`, { falha: "Não foi possível baixar o DAMDFE." }) }] : []),
        ...(d.chave ? [{ rotulo: "Baixar XML", icone: FileCode, aoTocar: () => void s.baixar(`/fiscal/mdfe/${d.id}/xml`, { falha: "Não foi possível baixar o XML." }) }] : []),
        ...(s.editar && (d.status === "pendente" || d.status === "autorizado" || d.status === "rejeitado") && d.chave
          ? [{ rotulo: "Consultar na SEFAZ", icone: ArrowsClockwise, aoTocar: () => void s.consultar(d) }]
          : []),
        ...(s.editar && d.status === "autorizado"
          ? [{ rotulo: "Incluir condutor", icone: UserPlus, aoTocar: () => s.setAcao({ tipo: "condutor", doc: d }) }]
          : []),
        ...(s.editar && d.status === "autorizado"
          ? [{ rotulo: "Encerrar MDF-e", icone: FlagCheckered, aoTocar: () => s.setAcao({ tipo: "encerrar", doc: d }) }]
          : []),
        ...(s.podeCancelar && d.status === "autorizado"
          ? [{ rotulo: "Cancelar MDF-e", icone: XCircle, perigo: true, aoTocar: () => s.setAcao({ tipo: "cancelar", doc: d }) }]
          : []),
      ]
    : [];

  return (
    <div className="f15b-sobreposta" data-testid="mdfe-detalhe">
      {/* Camada do detalhe registrada em filho ANTES da FolhaDeAcoes e das folhas de ação */}
      <CamadaDetalhe aberta aoFechar={onFechar} />
      <Tela
        nome={`mdfe-detalhe:${id}`}
        topo={
          <Topo
            titulo={d ? `MDF-e nº ${d.numero}` : "MDF-e"}
            subtitulo={d ? `${STATUS_MDFE[d.status]?.nome ?? d.status} · ${d.placa}` : undefined}
            aoVoltar={onFechar}
            acoes={acoesDetalhe.length > 0 ? [{ rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setMaisDetalhe(true), abre: "dialog" }] : undefined}
          />
        }
        rodape={
          principal ? (
            <RodapeTarefa secundaria={secundaria} acao={principal} />
          ) : null
        }
      >
        {erroDoDetalhe(q) ? (
          <ErroCarregar q={q} oque="o MDF-e" />
        ) : !d ? (
          <EsqueletoLista />
        ) : (
          <>
            {d.simulado && (
              <div className="f15b-aviso" data-tom="info">
                <span>Simulado, sem valor fiscal.</span>
              </div>
            )}
            {d.motivo && d.status !== "autorizado" && (
              <div className="f15b-aviso" data-tom="perigo">
                <span>{d.motivo}</span>
              </div>
            )}
            <div className="cel-cartao f15b-cartao">
              {d.chave && <p className="f15b-mono" style={{ fontSize: 13 }}>{formatarChaveMdfe(d.chave)}</p>}
              <dl className="f15b-dl">
                <div><dt>Situação</dt><dd>{STATUS_MDFE[d.status]?.nome ?? d.status}</dd></div>
                <div><dt>Protocolo</dt><dd className="f15b-mono">{d.protocolo || "—"}</dd></div>
                <div><dt>Emissão</dt><dd className="f15b-data">{dataHoraBR(d.emissao)}</dd></div>
                <div><dt>Percurso</dt><dd>{d.uf_inicio === d.uf_fim ? d.uf_inicio : `${d.uf_inicio} → ${d.uf_fim}`}</dd></div>
                <div><dt>Peso</dt><dd>{numeroAte(Number(d.peso_kg), 3)} kg</dd></div>
                <div className="f15b-destaque"><dt>Valor da carga</dt><dd>{brl(d.valor_carga)}</dd></div>
                <div><dt>Veículo</dt><dd className="f15b-mono">{[d.placa, ...d.reboques].join(" + ")}</dd></div>
                <div><dt>Condutores</dt><dd>{d.condutores.map((c) => c.nome).join(", ")}</dd></div>
                {d.pode_cancelar_ate && <div><dt>Cancelar até</dt><dd className="f15b-data">{dataHoraBR(d.pode_cancelar_ate)}</dd></div>}
              </dl>
            </div>

            <Recolhivel titulo={`NF-e por município (${d.itens?.length ?? 0})`} classe="f15b-rec" aberta>
              <div className="f15b-form">
                {[...porMunicipio.entries()].map(([mun, its]) => (
                  <div key={mun} className="f15b-item">
                    <b>{mun}</b>
                    {its.map((i) => (
                      <small key={i.chave} className="f15b-mono">{formatarChaveMdfe(i.chave)} · {brl(i.valor)}</small>
                    ))}
                  </div>
                ))}
              </div>
            </Recolhivel>

            {(d.eventos?.length ?? 0) > 0 && (
              <Recolhivel titulo={`Eventos (${d.eventos?.length ?? 0})`} classe="f15b-rec" aberta>
                <ul className="f15b-lista-itens">
                  {d.eventos?.map((e) => (
                    <li key={e.id} className="f15b-item" data-testid="mdfe-evento">
                      <b>{{ "110111": "Cancelamento", "110112": "Encerramento", "110114": "Inclusão de condutor" }[e.tipo]}</b>
                      <small>{e.aceito ? "Registrado" : "Recusado"}{e.protocolo ? ` · protocolo ${e.protocolo}` : ""} · {dataHoraBR(e.criado_em)}</small>
                      {!e.aceito && e.motivo && <small>{e.motivo}</small>}
                    </li>
                  ))}
                </ul>
              </Recolhivel>
            )}
          </>
        )}
      </Tela>
      <FolhaDeAcoes aberta={maisDetalhe} onFechar={() => setMaisDetalhe(false)} acoes={acoesDetalhe} />
    </div>
  );
}

function FolhaNaoEncerrados({ onFechar }: { onFechar: () => void }) {
  const q = useQuery({ queryKey: ["fiscal-mdfe-nao-encerrados"], queryFn: () => api.call(api.client.GET("/fiscal/mdfe/nao-encerrados", { params: { query: {} } })), staleTime: 0 });
  return (
    <Folha aberta titulo="MDF-e sem encerramento na SEFAZ" onFechar={onFechar} rodape={<Button type="button" className="cel-bt alto" onClick={onFechar}>Fechar</Button>}>
      <div className="f15b-folha f15b-form" data-testid="mdfe-nao-encerrados">
        {q.isLoading ? <Spinner /> : q.isError || !q.data ? <p className="f15b-erro" role="alert">{msgErro(q.error, "Não foi possível consultar a SEFAZ.")}</p> : (
          <>
            <p className="f15b-mudo">{q.data.aviso}</p>
            <ul className="f15b-lista-itens">
              {q.data.itens.map((i) => (
                <li key={i.chave} className="f15b-item">
                  <span className="f15b-mono">{formatarChaveMdfe(i.chave)}</span>
                  <small>{i.local_numero ? `MDF-e nº ${i.local_numero} do Nitrous · placa ${i.placa}. Use «Encerrar» no detalhe.` : "Não emitido pelo Nitrous."}</small>
                </li>
              ))}
            </ul>
          </>
        )}
      </div>
    </Folha>
  );
}

function FolhaVeiculos({ onFechar }: { onFechar: () => void }) {
  return (
    <Folha aberta titulo="Veículos de entrega" onFechar={onFechar} rodape={<Button type="button" className="cel-bt alto" onClick={onFechar}>Fechar</Button>}>
      <div className="f15b-folha f15b-aux-wrap" data-testid="mdfe-veiculos">
        <Suspense fallback={<Spinner />}>
          <VeiculosEntrega />
        </Suspense>
      </div>
    </Folha>
  );
}

/** Folha de emissão de MDF-e a partir da carga (usada em Vendas › Entregas no celular). */
export function FolhaEmitirMdfeCelular({
  titulo, sujo, pronto, emitindo, onFechar, onEmitir, children,
}: {
  titulo: string;
  sujo: boolean;
  pronto: boolean;
  emitindo: boolean;
  onFechar: () => void;
  onEmitir: () => void;
  children: ReactNode;
}) {
  const pergunta = useFecharComPergunta(sujo && !emitindo, onFechar);
  const fechar = () => {
    if (!emitindo) pergunta.pedir();
  };
  return (
    <>
      <Folha
        aberta
        titulo={titulo}
        onFechar={fechar}
        rodape={
          <div className="f15b-acoes" style={{ width: "100%" }}>
            <Button type="button" className="cel-bt alto" disabled={emitindo} onClick={fechar}>Cancelar</Button>
            <Button type="button" className="cel-bt primary alto" carregando={emitindo} disabled={!pronto || emitindo} onClick={onEmitir} data-testid="mdfe-emitir-confirmar">
              Emitir MDF-e
            </Button>
          </div>
        }
      >
        <span ref={pergunta.ref} hidden />
        <div className="f15b-folha f15b-form">
          <TravaDeEnvio enviando={emitindo} />
          {children}
        </div>
      </Folha>
      {pergunta.node}
    </>
  );
}

export default function MdfeCelular() {
  const s = useMdfeLista();
  const [maisAberto, setMaisAberto] = useEstadoDaTela("mdfe-lista:mais", false);
  const semRede = !s.lista.data && (s.lista.isPaused || (s.lista.isError && ehErroDeRede(s.lista.error)));

  const acoesMais: AcaoDaFolha[] = [
    ...(s.can("fiscal.mdfe.ver") ? [{ rotulo: "Consultar não encerrados", icone: Warning, aoTocar: () => s.setNaoEnc(true) }] : []),
    { rotulo: "Veículos de entrega", icone: Truck, aoTocar: () => s.setVeiculos(true) },
  ];

  const renderLinha = (d: MDFeDoc) => {
    const st = STATUS_MDFE[d.status] ?? { nome: d.status, cor: "cinza" };
    const percurso = d.uf_inicio === d.uf_fim ? d.uf_inicio : `${d.uf_inicio} → ${d.uf_fim}`;
    return (
      <li className="cel-linha" data-testid="mdfe-linha" data-status={d.status}>
        <button type="button" className="cel-linha-alvo" onClick={() => s.setDetalhe(d.id)} data-testid="mdfe-ver" aria-label={`Ver o MDF-e ${d.numero}`}>
          <span className="cel-linha-texto">
            <span className="cel-linha-titulo">MDF-e nº {d.numero} · {d.placa}</span>
            <span className="cel-linha-sec">
              <span>{percurso} · {d.qtd_nfe} NF-e{d.condutores.length ? ` · ${d.condutores.map((c) => c.nome).join(", ")}` : ""}</span>
              {d.simulado && <span className="f15b-selos"><span className="pill-t">simulado</span></span>}
              {(d.status === "rejeitado" || d.status === "pendente") && d.motivo && <small className="mdfe-motivo">{d.motivo}</small>}
            </span>
          </span>
          <span className="cel-linha-fim">
            <span className="cel-linha-valor">{brl(d.valor_carga)}</span>
            <span className="cel-situacao" data-tom={TOM_MDFE[d.status] ?? "neutro"}>{st.nome}</span>
          </span>
        </button>
      </li>
    );
  };

  return (
    <div className="f15b">
      <Tela
        nome="fiscal-mdfe-lista"
        topo={
          <Topo
            titulo="MDF-e"
            subtitulo="Manifesto eletrônico de documentos fiscais"
            acoes={[{ rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setMaisAberto(true), abre: "dialog" }]}
          />
        }
      >
        <p className="f15b-aviso" data-tom="info" data-testid="mdfe-homologacao" role="note">
          Somente homologação: os manifestos emitidos aqui não têm valor fiscal. A emissão em produção só é liberada após a homologação com a SEFAZ.
        </p>

        <BuscaCelular rotulo="Buscar MDF-e" valor={s.q} aoMudar={s.setQ} />

        <div className="f15b-pilulas">
          <Pilulas
            rotulo="Situação do MDF-e"
            valor={s.status || "todas"}
            aoEscolher={(v) => s.setStatus(v === "todas" ? "" : v)}
            opcoes={[
              { valor: "todas", rotulo: "Todas" },
              ...Object.entries(STATUS_MDFE).map(([valor, st]) => ({ valor, rotulo: st.nome })),
            ]}
          />
        </div>

        <div className="f15b-acoes">
          {s.can("fiscal.mdfe.ver") && (
            <Button type="button" className="cel-bt" onClick={() => s.setNaoEnc(true)} data-testid="mdfe-nao-encerrados-abrir">
              <Warning className="ic" />
              Não encerrados
            </Button>
          )}
          <Button type="button" className="cel-bt" onClick={() => s.setVeiculos(true)} data-testid="mdfe-veiculos-abrir">
            <Truck className="ic" />
            Veículos
          </Button>
        </div>

        {semRede ? (
          <EstadoSemConexao15B aoTentar={() => void s.lista.refetch()} />
        ) : (
          <ListaCelular
            consulta={s.lista}
            oque="os MDF-e"
            rotulo="MDF-e"
            itens={s.itens}
            chave={(d) => d.id}
            vazio={<Empty icon={<Truck />} title="Nenhum MDF-e ainda" text="Abra uma carga em Vendas › Entregas e use «Emitir MDF-e» quando ela estiver pronta." />}
            linha={renderLinha}
          />
        )}
      </Tela>

      {s.detalhe && <DetalheMdfeCelular id={s.detalhe} s={s} onFechar={() => s.setDetalhe(null)} />}
      {s.acao && <FolhaAcaoMdfe {...s.acao} onFechar={() => s.setAcao(null)} onFeito={() => { s.setAcao(null); void s.invalidar(); }} />}
      {s.veiculos && <FolhaVeiculos onFechar={() => s.setVeiculos(false)} />}
      {s.naoEnc && <FolhaNaoEncerrados onFechar={() => s.setNaoEnc(false)} />}
      <FolhaDeAcoes aberta={maisAberto} onFechar={() => setMaisAberto(false)} acoes={acoesMais} />
      {s.nodeConfirm}
    </div>
  );
}
