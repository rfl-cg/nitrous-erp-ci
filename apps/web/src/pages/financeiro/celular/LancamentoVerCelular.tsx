// Página de uma conta a pagar ou a receber no celular (CEL-13A).
// Uma ação principal por estado no rodapé (Analisar aprovação > Pagar/Receber > Reabrir > Editar > Duplicar),
// cobrança e recibo em folhas próprias, seções recolhíveis carregadas sob demanda, e todas as ações em «Mais ações».
import {
  ArrowCounterClockwise,
  Bell,
  CalendarPlus,
  CheckCircle,
  Copy,
  DotsThreeVertical,
  Envelope,
  HandCoins,
  PencilSimple,
  Printer,
  QrCode,
  Receipt,
  SealCheck,
  Trash,
  X,
} from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useRouter, useRouterState } from "@tanstack/react-router";
import { useState } from "react";
import { rotuloAcaoLancamento } from "../../../lib/auditoria-rotulos";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, dataHoraBR } from "../../../lib/format";
import { parseNum } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { useCan } from "../../../lib/session";
import { AprovacaoCaixa } from "../../../ui/AprovacaoCaixa";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { EsqueletoLista, SemConexao } from "../../../ui/celular/Estados";
import { FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, type AcaoTopo } from "../../../ui/celular/Topo";
import { CorpoDaLista } from "../../../ui/CorpoDaLista";
import { ErroCarregar, erroDoDetalhe, estadoDaLista } from "../../../ui/ErroCarregar";
import { historicoAssentado } from "../../../ui/layers";
import { ListaEnvios } from "../../../ui/ListaEnvios";
import { Mencionar } from "../../../ui/Mencionar";
import { Mudancas } from "../../../ui/Mudancas";
import { Button, Empty } from "../../../ui/ui";
import { TarefasDaConta } from "../../agenda/TarefasDaConta";
import { AbaterAdiantamentoModal, ErroSaldoAdiantamento } from "../AbaterAdiantamento";
import { DuplicarModal } from "../AjusteMassa";
import { EnviarBoletoModal } from "../BoletoEnvio";
import { CobrancaConta } from "../CobrancaConta";
import { dataBRd, RECEBIDO, ROTA, StatusSelo, type Tipo } from "../comum";
import { useNotaServicoDoRecebimento } from "../EmitirNotaServico";
import { EnvioDocumentoModal } from "../EnvioDocumento";
import { CANAL_ENVIO, DOC_ENVIO, NOME_ORIGEM, useLancamentoVer } from "../lancamento-ver-regras";
import { AnexosLancamento, entidadeLink, notaLink } from "../LancamentoVer";
import { PixModal } from "../Pix";
import { AprovarPagamentoCelular } from "./AprovarPagamentoCelular";
import { BaixaFolha } from "./BaixaFolha";
import "./financeiro-celular.css";

export default function LancamentoVerCelular({ tipo, id }: { tipo: Tipo; id: string }) {
  const can = useCan();
  const qc = useQueryClient();
  const nav = useNavigate();
  const router = useRouter();
  const daLista = useRouterState({ select: (s) => !!s.location.state.daLista });
  const voltar = () => (daLista ? router.history.back() : void nav({ to: ROTA[tipo] }));

  const [abertas, setAbertas] = useState({ eventos: false, envios: false, anotacoes: false });
  const [folha, setFolha] = useState<"" | "mais" | "cobrar" | "recibo">("");
  const [aprovando, setAprovando] = useEstadoDaTela(`fin-ver:${tipo}:${id}:aprovando`, false);

  const v = useLancamentoVer(tipo, id, abertas, true);
  const nfse = useNotaServicoDoRecebimento(id, v.podeNfse && folha === "mais");
  const l = v.l;
  const pagar = tipo === "pagar";
  const semRede = !l && (v.q.isPaused || (v.q.isError && ehErroDeRede(v.q.error)));

  if (!l || erroDoDetalhe(v.q)) {
    return (
      <div className="fin-cel">
        <Tela nome={`fin-${tipo}:${id}`} topo={<Topo titulo={pagar ? "Conta a pagar" : "Conta a receber"} aoVoltar={voltar} />}>
          {semRede ? (
            <>
              <SemConexao detalhe={`Os dados da conta aparecem quando a conexão voltar.`} />
              <Button type="button" className="cel-bt alto" onClick={() => void v.q.refetch()}>
                Tentar novamente
              </Button>
            </>
          ) : v.q.isLoading ? (
            <EsqueletoLista />
          ) : erroDoDetalhe(v.q) ? (
            <ErroCarregar q={v.q} oque="o lançamento" />
          ) : (
            <Empty
              title="Lançamento não encontrado"
              action={
                <Link to={ROTA[tipo]} className="btn">
                  Voltar
                </Link>
              }
            />
          )}
        </Tela>
      </div>
    );
  }

  const ap = v.alcada.q.data?.aprovacao;
  const decide = v.mostrarAlcada && ap?.estado === "pendente" && !!ap.pode_decidir;
  if (aprovando && decide && v.alcada.q.data) {
    return (
      <AprovarPagamentoCelular
        l={l}
        situacao={v.alcada.q.data}
        ap={ap}
        aoVoltar={() => setAprovando(false)}
        aoDecidir={() => {
          setAprovando(false);
          v.recarregar();
        }}
      />
    );
  }

  const ativas = l.baixas.filter((b) => !b.estornada);
  const saldoNum = parseNum(l.saldo);
  const saldoAdiant = v.adiant.data?.saldo;
  const subtituloConta = `${pagar ? "Conta a pagar" : "Conta a receber"} nº ${l.numero} · Venc. ${dataBRd(l.vencimento)}`;

  // ação principal por estado no rodapé: Analisar aprovação > Pagar/Receber > Reabrir > Editar > Duplicar
  type Principal = {
    id: string;
    rotulo: string;
    icone: typeof CheckCircle;
    aoTocar: () => void | Promise<unknown>;
    ocupado?: string;
    carregando?: boolean;
    testid?: string;
  };
  const principal: Principal | undefined = decide
    ? { id: "aprovacao", rotulo: "Analisar aprovação", icone: SealCheck, aoTocar: () => void setAprovando(true), testid: "analisar-aprovacao" }
    : v.podeBaixar
      ? { id: "baixar", rotulo: pagar ? "Pagar" : "Receber", icone: CheckCircle, aoTocar: () => void v.setBaixar(true), testid: "baixar" }
      : v.podeEstornar && l.status === "confirmado"
        ? { id: "reabrir", rotulo: "Reabrir", icone: ArrowCounterClockwise, aoTocar: () => v.estornar(), ocupado: "Reabrindo…", carregando: v.estornando, testid: "reabrir-conta" }
        : v.editavel
          ? { id: "editar", rotulo: "Editar", icone: PencilSimple, aoTocar: () => void nav({ to: `${ROTA[tipo]}/$id/editar`, params: { id } }) }
          : l.status === "cancelado" && v.podeDuplicar
            ? { id: "duplicar", rotulo: "Duplicar", icone: Copy, aoTocar: () => void v.setDup(true) }
            : undefined;

  const acoesCobrar: AcaoDaFolha[] = [
    ...(v.podePix ? [{ rotulo: "Gerar Pix e link de pagamento", icone: QrCode, aoTocar: () => v.setPix(true) }] : []),
    ...(v.podeBoleto ? [{ rotulo: "Enviar boleto", icone: Envelope, aoTocar: () => v.setBoleto(true) }] : []),
    ...(v.podeEnviarFatura ? [{ rotulo: "Enviar fatura por e-mail", icone: Envelope, aoTocar: () => v.setEnviarDoc("fatura") }] : []),
    ...(v.podeImprimirFatura ? [{ rotulo: "Imprimir fatura", icone: Printer, aoTocar: () => v.imprimir("fatura") }] : []),
  ];
  const acoesRecibo: AcaoDaFolha[] = [
    ...(v.podeImprimirRecibo ? [{ rotulo: "Imprimir recibo", icone: Printer, aoTocar: () => v.imprimir("recibo") }] : []),
    ...(v.podeEnviarRecibo ? [{ rotulo: "Enviar recibo por e-mail", icone: Envelope, aoTocar: () => v.setEnviarDoc("recibo") }] : []),
  ];

  const secundaria =
    principal?.id === "baixar" && !pagar && acoesCobrar.length > 0
      ? { rotulo: "Cobrar", icone: QrCode, aoTocar: () => setFolha("cobrar") }
      : principal?.id === "reabrir" && acoesRecibo.length > 0
        ? { rotulo: "Recibo", icone: Printer, aoTocar: () => setFolha("recibo") }
        : undefined;

  const acoesMais: AcaoDaFolha[] = [
    ...(v.podeBaixar && principal?.id !== "baixar" ? [{ rotulo: pagar ? "Pagar" : "Receber", icone: CheckCircle, aoTocar: () => v.setBaixar(true) }] : []),
    ...(v.podeAbater && saldoAdiant ? [{ rotulo: `Abater adiantamento (${brl(saldoAdiant)})`, icone: HandCoins, aoTocar: () => v.setAbater(true) }] : []),
    ...(v.podePix ? [{ rotulo: "Gerar Pix", icone: QrCode, aoTocar: () => v.setPix(true) }] : []),
    ...(v.podeBoleto ? [{ rotulo: "Enviar boleto", icone: Envelope, aoTocar: () => v.setBoleto(true) }] : []),
    ...(v.podeNfse ? [{ rotulo: nfse.notaId ? "Ver nota" : "Emitir nota de serviço", icone: Receipt, aoTocar: () => void nfse.abrir() }] : []),
    ...(v.podeEstornar ? [{ rotulo: "Cancelar confirmação", icone: X, aoTocar: () => void v.estornar() }] : []),
    ...(v.ag.pode ? [{ rotulo: "Agendar tarefa", icone: CalendarPlus, aoTocar: () => v.ag.abrir("tarefa") }, { rotulo: "Lembrar-me", icone: Bell, aoTocar: () => v.ag.abrir("lembrete") }] : []),
    ...(v.podeImprimirFatura ? [{ rotulo: "Imprimir fatura", icone: Printer, aoTocar: () => v.imprimir("fatura") }] : []),
    ...(v.podeImprimirRecibo ? [{ rotulo: "Imprimir recibo", icone: Printer, aoTocar: () => v.imprimir("recibo") }] : []),
    ...(v.podeEnviarFatura ? [{ rotulo: "Enviar fatura por e-mail", icone: Envelope, aoTocar: () => v.setEnviarDoc("fatura") }] : []),
    ...(v.podeEnviarRecibo ? [{ rotulo: "Enviar recibo por e-mail", icone: Envelope, aoTocar: () => v.setEnviarDoc("recibo") }] : []),
    ...(v.podeDuplicar ? [{ rotulo: "Duplicar", icone: Copy, aoTocar: () => v.setDup(true) }] : []),
    ...(v.podeCancelar ? [{ rotulo: `Cancelar ${v.rotulo}`, icone: X, aoTocar: () => void v.cancelar() }] : []),
    ...(v.podeExcluir ? [{ rotulo: "Excluir", icone: Trash, perigo: true, aoTocar: () => void v.excluir() }] : []),
  ];

  const topoAcoes: [AcaoTopo?, AcaoTopo?] = [
    v.editavel && principal?.id !== "editar" ? { rotulo: "Editar", icone: PencilSimple, aoTocar: () => void nav({ to: `${ROTA[tipo]}/$id/editar`, params: { id } }) } : undefined,
    acoesMais.length > 0 ? { rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setFolha("mais") } : undefined,
  ];

  const fechar = (qual: typeof folha) => () => setFolha((x) => (x === qual ? "" : x));

  return (
    <div className="fin-cel">
      <Tela
        nome={`fin-${tipo}:${id}`}
        testid="lancamento-celular"
        topo={<Topo titulo={l.descricao} subtitulo={subtituloConta} aoVoltar={voltar} acoes={topoAcoes} />}
        rodape={
          principal ? (
            <RodapeTarefa
              secundaria={secundaria}
              acao={{
                id: principal.id,
                rotulo: principal.rotulo,
                icone: principal.icone,
                aoTocar: principal.aoTocar,
                carregando: principal.carregando,
                rotuloCarregando: principal.ocupado,
                testid: principal.testid,
              }}
            />
          ) : undefined
        }
      >
        <section className="cel-cartao fin-cel-cartao">
          <div className="fin-cel-cartao-topo">
            <span className="fin-cel-valor-destaque">{brl(l.valor)}</span>
            <StatusSelo status={l.status} />
          </div>
          {(l.parcelas > 1 || (l.situacao_nome && l.situacao_nome !== "Confirmado" && l.situacao_nome !== "Em aberto")) && (
            <div className="fin-cel-selos">
              {l.parcelas > 1 && <span className="pill-t">Parcela {l.parcela}/{l.parcelas}</span>}
              {l.situacao_nome && l.situacao_nome !== "Confirmado" && l.situacao_nome !== "Em aberto" && <span className="pill-t">{l.situacao_nome}</span>}
            </div>
          )}
          {v.pago > 0 && saldoNum > 0 && (
            <p className="fin-cel-aviso">
              {RECEBIDO[tipo]} {brl(l.valor_pago)} · Restam {brl(l.saldo)} em aberto
            </p>
          )}
          {l.entidade_nome && <p className="fin-cel-mudo">{entidadeLink(l, can) ?? l.entidade_nome}</p>}
          <p className="fin-cel-mudo">Criado em {dataHoraBR(l.criado_em)}</p>
        </section>

        {v.mostrarAlcada && <AprovacaoCaixa tipo="pagamento" alvoId={id} semDecidir soAvisa />}

        {v.podeBaixar && <ErroSaldoAdiantamento q={v.adiant} />}
        {v.podeAbater && saldoAdiant && (
          <Button type="button" className="cel-bt alto" onClick={() => v.setAbater(true)} data-testid="abater-adiantamento">
            <HandCoins aria-hidden="true" />
            Abater adiantamento ({brl(saldoAdiant)} disponível)
          </Button>
        )}
        {v.ag.form(`${l.descricao} (${v.rotulo} nº ${l.numero})`)}

        <dl className="cel-cartao fin-cel-cartao fin-cel-dl">
          <div>
            <dt>Valor base</dt>
            <dd>{brl(l.valor_base)}</dd>
          </div>
          {parseNum(l.juros) > 0 && (
            <div>
              <dt>Juros</dt>
              <dd>+ {brl(l.juros)}</dd>
            </div>
          )}
          {parseNum(l.desconto) > 0 && (
            <div>
              <dt>Desconto</dt>
              <dd>− {brl(l.desconto)}</dd>
            </div>
          )}
          <div>
            <dt>{RECEBIDO[tipo]} até agora</dt>
            <dd data-testid="valor-pago">{brl(l.valor_pago)}</dd>
          </div>
          <div className="fin-cel-dl-destaque">
            <dt>Saldo em aberto</dt>
            <dd data-testid="saldo">{brl(l.saldo)}</dd>
          </div>
          <div>
            <dt>Compensação</dt>
            <dd>{l.data_baixa ? dataBRd(l.data_baixa) : "—"}</dd>
          </div>
          <div>
            <dt>Competência</dt>
            <dd>{dataBRd(l.competencia)}</dd>
          </div>
          <div>
            <dt>Forma de pagamento</dt>
            <dd>{l.forma_nome}</dd>
          </div>
          <div>
            <dt>Conta bancária</dt>
            <dd>{l.conta_bancaria_nome}</dd>
          </div>
          <div>
            <dt>Plano de contas</dt>
            <dd>
              {l.plano_conta_codigo} {l.plano_conta_nome}
            </dd>
          </div>
          {l.centro_custo_nome && (
            <div>
              <dt>Centro de custo</dt>
              <dd>{l.centro_custo_nome}</dd>
            </div>
          )}
          <div>
            <dt>{pagar ? "Fornecedor" : "Cliente"}</dt>
            <dd>{entidadeLink(l, can) ?? (l.entidade_nome || "—")}</dd>
          </div>
          {(l.nfe || notaLink(l, can)) && (
            <div>
              <dt>NF-e</dt>
              <dd className="mono">{notaLink(l, can) ?? l.nfe}</dd>
            </div>
          )}
          <div>
            <dt>Loja</dt>
            <dd>{l.loja_nome}</dd>
          </div>
          <div>
            <dt>Origem</dt>
            <dd>{NOME_ORIGEM(tipo, l.origem)}</dd>
          </div>
          {l.observacao && (
            <div>
              <dt>Observação</dt>
              <dd>{l.observacao}</dd>
            </div>
          )}
        </dl>

        {l.rateio.length > 0 && (
          <Recolhivel classe="fin-recolhivel" titulo={`Rateio (${l.rateio.length})`}>
            {l.rateio.map((r, i) => (
              <div key={i} className="fin-cel-baixa-it">
                <div className="fin-cel-baixa-cab">
                  <span>
                    {r.plano_conta_codigo} {r.plano_conta_nome}
                  </span>
                  <strong>{brl(r.valor)}</strong>
                </div>
                <span className="fin-cel-baixa-meta">
                  {[r.centro_custo_nome || "Sem centro de custo", `${r.percentual}%`].join(" · ")}
                </span>
              </div>
            ))}
          </Recolhivel>
        )}

        {l.parcelas_grupo.length > 1 && (
          <Recolhivel classe="fin-recolhivel" titulo={`Parcelas (${l.parcelas_grupo.length})`}>
            {l.parcelas_grupo.map((p) => (
              <div key={p.id} className="fin-cel-baixa-it">
                <div className="fin-cel-baixa-cab">
                  <Link to={`${ROTA[tipo]}/$id`} params={{ id: p.id }}>
                    Parcela {p.parcela}/{l.parcelas} · nº {p.numero}
                  </Link>
                  <strong>{brl(p.valor)}</strong>
                </div>
                <div className="fin-cel-baixa-cab">
                  <span className="fin-cel-baixa-meta">Vence em {dataBRd(p.vencimento)}</span>
                  <StatusSelo status={p.status} />
                </div>
              </div>
            ))}
          </Recolhivel>
        )}

        <TarefasDaConta origemTipo="lancamento" origemId={id} />

        <Recolhivel classe="fin-recolhivel" titulo={`Baixas (${ativas.length})`} aberta={l.baixas.length > 0}>
          {l.baixas.length === 0 ? (
            <p className="fin-cel-mudo">Quando o {v.rotulo} for baixado (total ou parcialmente), o histórico aparece aqui.</p>
          ) : (
            <div data-testid="baixas">
              {l.baixas.map((b) => (
                <div key={b.id} className={`fin-cel-baixa-it${b.estornada ? " estornada" : ""}`}>
                  <div className="fin-cel-baixa-cab">
                    <span>{dataBRd(b.data)}</span>
                    <strong>{brl(b.valor)}</strong>
                  </div>
                  <span className="fin-cel-baixa-meta">
                    {[b.forma_nome, b.conta_nome].filter(Boolean).join(" · ")}
                  </span>
                  {(parseNum(b.juros) + parseNum(b.multa) > 0 || parseNum(b.desconto) > 0 || parseNum(b.tarifa) > 0) && (
                    <span className="fin-cel-baixa-meta">
                      {[
                        parseNum(b.juros) + parseNum(b.multa) > 0
                          ? `Juros/multa ${brl(parseNum(b.juros) + parseNum(b.multa))}${b.juros_plano_nome ? ` (${b.juros_plano_nome})` : ""}`
                          : "",
                        parseNum(b.desconto) > 0 ? `Desconto ${brl(b.desconto)}${b.desconto_plano_nome ? ` (${b.desconto_plano_nome})` : ""}` : "",
                        parseNum(b.tarifa) > 0 ? `Tarifa ${brl(b.tarifa)}${b.tarifa_plano_nome ? ` (${b.tarifa_plano_nome})` : ""}` : "",
                      ]
                        .filter(Boolean)
                        .join(" · ")}
                    </span>
                  )}
                  {b.observacao && <span className="fin-cel-baixa-meta">{b.observacao}</span>}
                  <span className="fin-cel-baixa-meta">
                    {b.ator_nome}
                    {b.estornada && ` · Estornada por ${b.estornada_por} em ${dataHoraBR(b.estornada_em)}`}
                  </span>
                  {!b.estornada && can("financeiro.baixar") && l.origem !== "transferencia" && l.origem !== "adiantamento" && (
                    <div style={{ marginTop: 4 }}>
                      <Button type="button" className="cel-bt" onClick={() => void v.estornar(b.id)}>
                        Estornar
                      </Button>
                    </div>
                  )}
                </div>
              ))}
            </div>
          )}
        </Recolhivel>

        {!pagar && can("financeiro.receber.ver") && (
          <Recolhivel classe="fin-recolhivel" titulo="Cobrança">
            <CobrancaConta id={id} />
          </Recolhivel>
        )}

        <Recolhivel
          classe="fin-recolhivel"
          titulo="Anotações"
          aoAlternar={(ab) => ab && setAbertas((x) => (x.anotacoes ? x : { ...x, anotacoes: true }))}
        >
          {estadoDaLista(v.notas, false) === "erro" && <ErroCarregar q={v.notas} oque="as anotações" />}
          {(v.notas.data ?? []).map((n) => (
            <div key={n.id} className="fin-cel-nota-it">
              <b>{n.ator_nome}</b>
              <small>{dataHoraBR(n.criado_em)}</small>
              <div>{n.texto}</div>
            </div>
          ))}
          <div className="fin-cel-nota-add">
            <input
              value={v.nota}
              onChange={(e) => v.setNota(e.target.value)}
              placeholder="Informe um comentário…"
              aria-label="Novo comentário"
              onKeyDown={(e) => e.key === "Enter" && void v.anotar()}
            />
            <Mencionar m={v.mencoes} texto={v.nota} mudar={v.setNota} />
            <Button type="button" className="cel-bt" disabled={!v.nota.trim() || v.anotando} onClick={() => void v.anotar()}>
              Comentar
            </Button>
          </div>
        </Recolhivel>

        <Recolhivel classe="fin-recolhivel" titulo="Anexos">
          <AnexosLancamento tipo={tipo} id={id} podeEditar={can(`financeiro.${tipo}.editar`) && l.status !== "cancelado"} />
        </Recolhivel>

        <Recolhivel
          classe="fin-recolhivel"
          titulo="Envios"
          aoAlternar={(ab) => ab && setAbertas((x) => (x.envios ? x : { ...x, envios: true }))}
        >
          <CorpoDaLista q={v.envios} oque="os envios">
            <ListaEnvios
              classe="fin-timeline"
              vazioTitulo="Ainda não há envios."
              vazioTexto="O histórico de envios para este lançamento será exibido aqui"
              itens={(v.envios.data ?? []).map((e) => ({
                id: e.id,
                falhou: e.status === "falhou",
                texto: `${DOC_ENVIO[e.documento] ?? e.documento} · ${CANAL_ENVIO[e.canal] ?? e.canal} para ${e.destino} · ${e.status === "enviado" ? "Enviado" : `Falhou${e.erro ? `: ${e.erro}` : ""}`}`,
                meta: e.ator_nome,
                criado_em: e.criado_em,
              }))}
            />
          </CorpoDaLista>
        </Recolhivel>

        <Recolhivel
          classe="fin-recolhivel"
          titulo="Eventos"
          aoAlternar={(ab) => ab && setAbertas((x) => (x.eventos ? x : { ...x, eventos: true }))}
        >
          {estadoDaLista(v.eventos, false) === "erro" && <ErroCarregar q={v.eventos} oque="o histórico" />}
          <ul className="fin-timeline" data-testid="historico-eventos">
            {(v.eventos.data ?? []).map((ev) => {
              const tomEvento = ev.acao === "baixa" ? "ok" : ev.acao === "cancelado" || ev.acao === "baixa_estornada" ? "mau" : "";
              return (
                <li key={ev.id} title={rotuloAcaoLancamento(ev.acao).codigo} className={tomEvento}>
                  {rotuloAcaoLancamento(ev.acao).texto}
                  {ev.acao === "atualizado" && <Mudancas dados={ev.dados} />}
                  <small>
                    {ev.ator_nome} · {dataHoraBR(ev.criado_em)}
                  </small>
                </li>
              );
            })}
          </ul>
        </Recolhivel>

        <Recolhivel classe="fin-recolhivel" titulo="Linha do tempo">
          {(() => {
            const vencimentoClasse = l.status === "atrasado" ? "mau" : undefined;
            return (
              <ul className="fin-timeline">
                <li>
                  A cobrança foi criada
                  <small>{dataHoraBR(l.criado_em)}</small>
                </li>
                <li className={vencimentoClasse}>
                  Vencimento
                  <small>{dataBRd(l.vencimento)}</small>
                </li>
                {ativas.map((b) => (
                  <li key={b.id} className="ok">
                    {b.valor === l.valor || l.status === "confirmado" ? "Baixa registrada" : "Baixa parcial"} · {brl(b.valor)}
                    <small>
                      {dataBRd(b.data)} · {b.ator_nome}
                    </small>
                  </li>
                ))}
                {l.status === "cancelado" && <li className="mau">Cancelado</li>}
              </ul>
            );
          })()}
        </Recolhivel>

        <FolhaDeAcoes aberta={folha === "mais"} onFechar={fechar("mais")} acoes={acoesMais} />
        <FolhaDeAcoes aberta={folha === "cobrar"} titulo="Cobrar conta" onFechar={fechar("cobrar")} acoes={acoesCobrar} />
        <FolhaDeAcoes aberta={folha === "recibo"} titulo="Recibo" onFechar={fechar("recibo")} acoes={acoesRecibo} />

        {v.baixar && <BaixaFolha tipo={tipo} lanc={l} onClose={() => v.setBaixar(false)} onDone={() => (v.setBaixar(false), v.recarregar())} />}
        {v.enviarDoc && <EnvioDocumentoModal tipo={tipo} id={l.id} modelo={v.enviarDoc} onClose={() => v.setEnviarDoc(null)} />}
        {v.abater && v.adiant.data && (
          <AbaterAdiantamentoModal
            lanc={l}
            disponivel={v.adiant.data.saldo}
            onClose={() => v.setAbater(false)}
            onDone={() => {
              v.setAbater(false);
              qc.invalidateQueries({ queryKey: ["fin-adiantamento-saldo"] });
              v.recarregar();
            }}
          />
        )}
        {v.boleto && <EnviarBoletoModal contas={[{ id: l.id, numero: l.numero }]} onClose={() => (v.setBoleto(false), v.recarregar())} />}
        {v.pix && (
          <PixModal
            lancamento={l}
            onClose={() => v.setPix(false)}
            onBaixar={v.podeBaixar ? () => (v.setPix(false), v.setBaixar(true)) : undefined}
          />
        )}
        {v.dup && (
          <DuplicarModal
            tipo={tipo}
            lanc={l}
            onClose={() => v.setDup(false)}
            onDone={(n) => {
              v.setDup(false);
              v.recarregar();
              void historicoAssentado().then(() => nav({ to: `${ROTA[tipo]}/$id/editar`, params: { id: n.id } }));
            }}
          />
        )}
        {v.node}
      </Tela>
    </div>
  );
}
