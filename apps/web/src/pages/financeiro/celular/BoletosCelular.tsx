// Boletos emitidos no celular (CEL-14B): desenho `boletos.webp` com busca, pílulas de situação,
// lista paginada, folha de detalhe com documento/ações/histórico, folha de filtros, gerar boletos e enviar ao cliente.
import { Barcode, ClockCounterClockwise, DotsThreeVertical, DownloadSimple, EnvelopeSimple, FileArrowDown, FileArrowUp, Flag, Plus, Printer, Prohibit } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useId } from "react";
import { fmtDataHoraSeg, hojeISO } from "../../../lib/datas";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, plural } from "../../../lib/format";
import { useListaPaginada } from "../../../lib/useListaPaginada";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { Folha, FolhaDeAcoes, FolhaDeFiltros, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular, TotalDaLista } from "../../../ui/celular/ListaCelular";
import { PERIODO_INCOMPLETO, usePeriodoDaFolha } from "../../../ui/celular/PeriodoDaFolha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { CorpoDaLista } from "../../../ui/CorpoDaLista";
import { ErroApoio, ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { Microfone } from "../../../ui/Microfone";
import { Button, Empty, Field, Input, Spinner, useToast } from "../../../ui/ui";
import { EnviarBoletoModal } from "../BoletoEnvio";
import { AvisoHomologacao, BoletoDocumento, SITUACAO_BOLETO, type Boleto } from "../boletoComum";
import "../boletos.css";
import {
  BUSCA_BOLETOS_VAZIA,
  contarFiltrosBoletos,
  imprimirBoletoDocumento,
  NOME_EVENTO_BOLETO,
  useBoletoDetalhe,
  useBoletosTela,
  useGerarBoletos,
} from "../boletosRegras";
import { CampoPlanoConta, CamposConta } from "../CamposConta";
import { contasDoPlano, dataBRd, EntidadeEscolhida, OQUE, VazioPeriodo, type Periodo } from "../comum";
import { EstadoSemConexao14b, tomDaCor } from "./comum-14b";
import "./fin-cel-14b.css";

function textoVencimento(b: Boleto): string {
  if (b.situacao === "pago" && (b.pago_em || b.data_baixa)) return `Pago em ${dataBRd(b.pago_em || b.data_baixa)}`;
  if (!b.vencimento) return "";
  const hoje = hojeISO();
  if (b.vencimento < hoje && b.situacao !== "pago" && b.situacao !== "cancelado") {
    const dias = Math.round((new Date(`${hoje}T12:00:00`).getTime() - new Date(`${b.vencimento.slice(0, 10)}T12:00:00`).getTime()) / 86_400_000);
    if (dias > 0) return `Venceu há ${dias} ${plural(dias, "dia", "dias")}`;
  }
  return `Vencimento ${dataBRd(b.vencimento)}`;
}

export default function BoletosCelular() {
  const nav = useNavigate();
  const toast = useToast();
  const t = useBoletosTela({ carregarApoio: false, paginada: true });
  const [maisAberto, setMaisAberto] = useEstadoDaTela("boletos:cel:mais", false);
  const [periodoAberto, setPeriodoAberto] = useEstadoDaTela("boletos:cel:periodo", false);
  const [rascunhoPeriodo, setRascunhoPeriodo] = useEstadoDaTela<Periodo>("boletos:cel:periodo-rascunho", () => t.periodo);

  const lista = useListaPaginada(
    ["boletos", "cel", t.busca, t.situacao, t.filtro, t.periodo.de, t.periodo.ate],
    (page, per_page) => t.consultar(t.busca || undefined, page, per_page),
  );

  const itens = lista.data?.items ?? [];
  const resumo = lista.data?.resumo ?? [];
  const totalGeral = lista.data?.total ?? 0;
  const somaGeral = lista.data?.soma;
  const vazioTotal = !lista.isLoading && itens.length === 0 && !t.busca && !t.filtrando && !t.situacao;
  const semRedePausada = !lista.data && lista.isPaused && !lista.isError;
  const boletoAberto = t.ver ? itens.find((b) => b.id === t.ver) : undefined;

  const periodoFolha = usePeriodoDaFolha(rascunhoPeriodo, setRascunhoPeriodo, "fin14");
  const periodoFiltro = usePeriodoDaFolha(t.periodo, t.setPeriodo, "fin14");

  const acoesMais: AcaoDaFolha[] = [
    ...(t.can("financeiro.boletos.criar") ? [{ rotulo: "Gerar boletos", icone: Barcode, aoTocar: () => t.setGerar(true) }] : []),
    ...(t.can("financeiro.receber.criar") ? [{ rotulo: "Novo boleto", icone: Plus, aoTocar: () => void nav({ to: "/financeiro/contas-a-receber/novo" }) }] : []),
    ...(t.can("financeiro.boletos.exportar") ? [{ rotulo: "Exportar remessa", icone: FileArrowUp, aoTocar: () => void nav({ to: "/financeiro/boletos/remessa" }) }] : []),
    ...(t.can("financeiro.boletos.importar") ? [{ rotulo: "Importar retorno", icone: FileArrowDown, aoTocar: () => void nav({ to: "/financeiro/boletos/retorno" }) }] : []),
  ];

  const resumoAtivo = t.situacao ? resumo.find((r) => r.situacao === t.situacao) : undefined;

  return (
    <div className="fin14-cel">
      <Tela
        nome="financeiro-boletos"
        topo={
          <Topo
            titulo="Boletos"
            subtitulo={t.periodo.rotulo}
            aoTocarSubtitulo={() => {
              setRascunhoPeriodo(t.periodo);
              setPeriodoAberto(true);
            }}
            aoVoltar={() => window.history.back()}
            acoes={acoesMais.length > 0 ? [{ rotulo: "Mais ações", icone: DotsThreeVertical, abre: "dialog", aoTocar: () => setMaisAberto(true) }] : undefined}
          />
        }
      >
        <BuscaCelular
          rotulo="Cliente, número ou valor"
          valor={t.q}
          aoMudar={t.setQ}
          aoFiltrar={() => t.setAvancada(true)}
          filtrosAtivos={contarFiltrosBoletos(t.filtro)}
          ditado={<Microfone aoTexto={t.setQ} />}
          testid="busca-boleto"
        />

        {resumo.length > 0 && (
          <Pilulas
            rotulo="Situação dos boletos"
            valor={t.situacao || "todos"}
            aoEscolher={(v) => t.setSituacao(v === "todos" ? "" : v)}
            opcoes={[
              { valor: "todos", rotulo: "Todos", quantidade: resumo.reduce((s, r) => s + r.quantidade, 0) },
              ...resumo.map((r) => ({
                valor: r.situacao,
                rotulo: SITUACAO_BOLETO[r.situacao]?.rotulo ?? r.situacao,
                quantidade: r.quantidade,
              })),
            ]}
          />
        )}

        {itens.length > 0 && (
          <TotalDaLista
            rotulo={
              resumoAtivo
                ? `${SITUACAO_BOLETO[resumoAtivo.situacao]?.rotulo ?? resumoAtivo.situacao} (${resumoAtivo.quantidade})`
                : `Total de ${totalGeral} ${plural(totalGeral, "boleto", "boletos")}`
            }
            valor={brl(resumoAtivo ? resumoAtivo.valor : somaGeral)}
          />
        )}

        {semRedePausada ? (
          <EstadoSemConexao14b aoTentar={() => void lista.refetch()} />
        ) : (
          <ListaCelular
            consulta={lista}
            oque="os boletos"
            rotulo="Boletos emitidos"
            itens={itens}
            chave={(b) => b.id}
            paginacao={lista}
            vazio={
              vazioTotal ? (
                <div data-testid="boletos-vazio">
                  <Empty
                    icon={<Barcode className="ic" />}
                    title="Nenhum boleto emitido"
                    text="Os boletos são gerados a partir dos recebimentos com forma de pagamento boleto. Aqui é possível imprimir, enviar ao cliente e gerar remessa."
                    action={
                      <div className="fin14-acoes-linha">
                        {t.can("financeiro.receber.criar") && (
                          <Button className="cel-bt primary" onClick={() => void nav({ to: "/financeiro/contas-a-receber/novo" })}>
                            <Plus aria-hidden="true" />
                            Novo boleto
                          </Button>
                        )}
                        {t.can("financeiro.boletos.criar") && (
                          <Button className="cel-bt" onClick={() => t.setGerar(true)}>
                            Gerar a partir de recebimentos
                          </Button>
                        )}
                      </div>
                    }
                  />
                  <div className="fin14-benef">
                    <div>
                      <b>Envio por e-mail e WhatsApp</b>
                      <small>Envie o boleto ao cliente diretamente pela lista.</small>
                    </div>
                    <div>
                      <b>Remessa para o banco</b>
                      <small>Exporte o arquivo de remessa com os boletos.</small>
                    </div>
                    <div>
                      <b>Retorno do banco</b>
                      <small>Importe o arquivo de retorno para atualizar os boletos.</small>
                    </div>
                  </div>
                </div>
              ) : t.situacao || t.filtrando || t.busca ? (
                <Empty
                  title="Nenhum boleto encontrado"
                  text="Altere os filtros ou o período para consultar outros boletos."
                  action={
                    <Button className="cel-bt" onClick={t.limpar}>
                      Limpar filtros
                    </Button>
                  }
                />
              ) : (
                <VazioPeriodo periodo={t.periodo} ultimoEm={null} oque="boleto" artigo="o" onVer={t.setPeriodo} icon={<Barcode className="ic" />} />
              )
            }
            linha={(b) => {
              const sit = SITUACAO_BOLETO[b.situacao] ?? { rotulo: b.situacao, cor: "cinza" };
              const fantasia = b.entidade_fantasia && b.entidade_fantasia !== b.entidade_nome ? b.entidade_fantasia : "";
              const secPartes = [
                textoVencimento(b),
                fantasia,
                b.entidade_nome ? `${b.descricao}${b.parcelas > 1 ? ` (${b.parcela}/${b.parcelas})` : ""}` : "",
                `Boleto nº ${b.nosso_numero}`,
                b.motivo || "",
              ].filter(Boolean);
              return (
                <Linha
                  testid="linha-boleto"
                  titulo={b.entidade_nome || b.descricao}
                  secundaria={secPartes.join(" · ")}
                  valor={brl(b.valor)}
                  situacao={{ texto: sit.rotulo, tom: tomDaCor(sit.cor) }}
                  abreDialogo
                  aoTocar={() => t.setVer(b.id)}
                />
              );
            }}
          />
        )}
      </Tela>

      <FolhaDeAcoes aberta={maisAberto} onFechar={() => setMaisAberto(false)} acoes={acoesMais} />

      <FolhaDeFiltros
        aberta={periodoAberto}
        titulo="Período dos boletos"
        onFechar={() => setPeriodoAberto(false)}
        onLimpar={() => {
          const todos = { de: "", ate: "", rotulo: "Todo o período" };
          periodoFolha.limpar(todos);
          setRascunhoPeriodo(todos);
          t.setPeriodo(todos);
          setPeriodoAberto(false);
        }}
        onAplicar={() => {
          const dig = periodoFolha.digitado();
          if (dig === null) {
            toast(PERIODO_INCOMPLETO, "erro");
            return;
          }
          t.setPeriodo(dig ?? rascunhoPeriodo);
          setPeriodoAberto(false);
        }}
        rotuloAplicar="Aplicar período"
      >
        <div className="fin14-stack">{periodoFolha.bloco}</div>
      </FolhaDeFiltros>

      <FolhaDeFiltros
        aberta={t.avancada}
        titulo="Filtrar boletos"
        onFechar={() => t.setAvancada(false)}
        onLimpar={() => {
          t.setForm(BUSCA_BOLETOS_VAZIA);
          t.limpar();
        }}
        onAplicar={() => {
          const dig = periodoFiltro.digitado();
          if (dig === null) {
            toast(PERIODO_INCOMPLETO, "erro");
            return;
          }
          if (dig) t.setPeriodo(dig);
          t.aplicar();
        }}
        rotuloAplicar="Aplicar filtros"
      >
        <div className="fin14-stack">
          <ErroApoio
            consultas={[
              [t.plano, OQUE.plano],
              [t.centros, OQUE.centros],
              [t.formas, OQUE.formas],
              [t.contas, OQUE.contas],
            ]}
          />
          {periodoFiltro.bloco}
          <div className="fin14-par">
            <Field label="Cód. interno">
              <Input inputMode="numeric" value={t.form.numero} onChange={(e) => t.setForm({ ...t.form, numero: e.target.value })} />
            </Field>
            <Field label="Nº boleto">
              <Input value={t.form.nosso} onChange={(e) => t.setForm({ ...t.form, nosso: e.target.value })} />
            </Field>
          </div>
          <Field label="Descrição">
            <Input value={t.form.descricao} onChange={(e) => t.setForm({ ...t.form, descricao: e.target.value })} />
          </Field>
          <CampoPlanoConta valor={t.form} onChange={t.setForm} contas={contasDoPlano(t.plano.data, "receber")} />
          <Field como="grupo" label="Cliente">
            <EntidadeEscolhida
              tipo="cliente"
              escolhida={t.form.clienteId ? { nome: t.form.clienteNome } : null}
              onPick={(p) => t.setForm({ ...t.form, clienteId: p.id, clienteNome: p.nome })}
              onLimpar={() => t.setForm({ ...t.form, clienteId: "", clienteNome: "" })}
              rotulo="Limpar"
            />
          </Field>
          <CamposConta
            valor={t.form}
            onChange={t.setForm}
            situacoes={Object.entries(SITUACAO_BOLETO).map(([value, s]) => ({ value, label: s.rotulo }))}
            contas={t.contas.data?.items ?? []}
            centros={t.centros.data ?? []}
            formas={(t.formas.data ?? []).filter((f) => f.emite_boleto)}
            rotuloForma="Forma de recebimento"
            nfse
          />
        </div>
      </FolhaDeFiltros>

      {t.ver && (
        <BoletoDetalheFolha
          id={t.ver}
          resumo={boletoAberto}
          t={t}
          onFechar={() => t.setVer(null)}
          onVerRecebimento={(lancId) => {
            t.setVer(null);
            void nav({ to: "/financeiro/contas-a-receber/$id", params: { id: lancId } });
          }}
          onIrRemessa={() => {
            t.setVer(null);
            void nav({ to: "/financeiro/boletos/remessa" });
          }}
        />
      )}

      {t.gerar && (
        <GerarBoletosFolha
          onFechar={() => t.setGerar(false)}
          onDone={() => {
            t.setGerar(false);
            t.recarregar();
          }}
        />
      )}

      {t.envio && <EnviarBoletoModal contas={t.envio} onClose={() => t.setEnvio(null)} />}

      {t.conferindo && (
        <ConferirEmissaoFolha
          boleto={t.conferindo}
          codigo={t.codigoConf}
          erro={t.erroConf}
          ocupado={t.conferindoEmissao}
          aoMudarCodigo={(v) => {
            t.setCodigoConf(v);
            t.setErroConf("");
          }}
          aoVincular={() => void t.conferir(t.conferindo!, true, t.codigoConf)}
          onFechar={() => {
            t.setConferindo(null);
            t.setCodigoConf("");
            t.setErroConf("");
          }}
        />
      )}

      {t.confirmNode}
    </div>
  );
}

function BoletoDetalheFolha({
  id,
  resumo,
  t,
  onFechar,
  onVerRecebimento,
  onIrRemessa,
}: {
  id: string;
  resumo?: Boleto;
  t: ReturnType<typeof useBoletosTela>;
  onFechar: () => void;
  onVerRecebimento: (lancamentoId: string) => void;
  onIrRemessa: () => void;
}) {
  const { podeImp, det, eventos } = useBoletoDetalhe(id);
  const b = det.data ?? resumo;
  const sit = b ? (SITUACAO_BOLETO[b.situacao] ?? { rotulo: b.situacao, cor: "cinza" }) : null;
  const fantasia = b?.entidade_fantasia && b.entidade_fantasia !== b.entidade_nome ? b.entidade_fantasia : "";
  const cancelado = b?.situacao === "cancelado";

  return (
    <Folha
      aberta
      titulo={b ? `Boleto nº ${b.nosso_numero}` : "Boleto"}
      onFechar={onFechar}
      testid="folha-boleto-detalhe"
      rodape={
        <>
          <Button type="button" className="cel-bt alto" onClick={onFechar}>
            Fechar
          </Button>
          {podeImp && (
            <Button
              type="button"
              className="cel-bt primary alto"
              onClick={imprimirBoletoDocumento}
              disabled={!det.data || cancelado}
              data-testid="imprimir"
            >
              <Printer aria-hidden="true" />
              Imprimir
            </Button>
          )}
        </>
      }
    >
      <div className="fin14-stack">
        {b && (
          <div className="fin14-cartao">
            <div className="fin14-check-topo">
              <strong>{b.entidade_nome || b.descricao}</strong>
              <span className="fin14-num">{brl(b.valor)}</span>
            </div>
            {fantasia && <small className="fin14-mudo">{fantasia}</small>}
            <p className="fin14-mudo">
              Recebimento nº {b.lancamento_numero} · {b.forma_nome}
              {b.loja_nome ? ` · ${b.loja_nome}` : ""}
            </p>
            <dl className="fin14-pares">
              {sit && (
                <div>
                  <dt>Situação</dt>
                  <dd>
                    <span className="cel-situacao" data-tom={tomDaCor(sit.cor)}>
                      {sit.rotulo}
                    </span>
                  </dd>
                </div>
              )}
              {b.vencimento && (
                <div>
                  <dt>Vencimento</dt>
                  <dd className="fin14-num">{dataBRd(b.vencimento)}</dd>
                </div>
              )}
              {b.competencia && (
                <div>
                  <dt>Competência</dt>
                  <dd className="fin14-num">{dataBRd(b.competencia)}</dd>
                </div>
              )}
              {(b.pago_em || b.data_baixa) && (
                <div>
                  <dt>Compensação</dt>
                  <dd className="fin14-num">{dataBRd(b.pago_em || b.data_baixa)}</dd>
                </div>
              )}
              {b.plano_conta_nome && (
                <div>
                  <dt>Plano de contas</dt>
                  <dd>
                    {b.plano_conta_codigo} {b.plano_conta_nome}
                  </dd>
                </div>
              )}
            </dl>
            {b.motivo && <p className="fin14-mudo">{b.motivo}</p>}
          </div>
        )}

        {b && (
          <div className="fin14-acoes-linha">
            {t.podeEnviar && !cancelado && (
              <Button
                type="button"
                className="cel-bt"
                disabled={det.isFetching}
                onClick={() => {
                  onFechar();
                  t.setEnvio([{ id: b.lancamento_id, numero: b.lancamento_numero }]);
                }}
                data-testid="boleto-enviar-cliente"
              >
                <EnvelopeSimple aria-hidden="true" />
                Enviar ao cliente
              </Button>
            )}
            <Button type="button" className="cel-bt" onClick={() => onVerRecebimento(b.lancamento_id)}>
              <DownloadSimple aria-hidden="true" />
              Ver recebimento
            </Button>
            {b.canal === "api" && t.can("financeiro.baixar") && (
              <Button type="button" className="cel-bt" disabled={t.consultandoBanco || det.isFetching} onClick={() => void t.consultarBanco(b)} data-testid="boleto-consultar-banco">
                <ClockCounterClockwise aria-hidden="true" />
                Consultar no banco
              </Button>
            )}
            {b.canal === "api" && b.nosso_numero && podeImp && !cancelado && (
              <Button type="button" className="cel-bt" disabled={t.baixando} onClick={() => void t.pdfBanco(b)}>
                <FileArrowDown aria-hidden="true" />
                Baixar PDF do banco
              </Button>
            )}
            {b.a_conferir && t.can("financeiro.boletos.editar") && (
              <>
                <Button type="button" className="cel-bt" disabled={t.conferindoEmissao || det.isFetching} onClick={() => void t.naoRegistrado(b)} data-testid="boleto-conferi-nao">
                  Não foi registrado
                </Button>
                <Button
                  type="button"
                  className="cel-bt"
                  disabled={t.conferindoEmissao || det.isFetching}
                  onClick={() => {
                    onFechar();
                    t.setConferindo(b);
                    t.setErroConf("");
                  }}
                  data-testid="boleto-conferi-sim"
                >
                  Foi registrado
                </Button>
              </>
            )}
            {t.can("financeiro.boletos.exportar") && b.canal !== "api" && (b.situacao === "nao_enviado" || b.instrucao) && (
              <Button type="button" className="cel-bt" onClick={onIrRemessa}>
                <FileArrowUp aria-hidden="true" />
                Incluir em remessa
              </Button>
            )}
            {t.can("financeiro.boletos.editar") && b.canal !== "api" && b.situacao === "enviado" && !b.instrucao && (
              <Button type="button" className="cel-bt" disabled={t.protestando || det.isFetching} onClick={() => void t.protestar(b)}>
                <Flag aria-hidden="true" />
                Protestar
              </Button>
            )}
            {t.can("financeiro.boletos.editar") && (b.situacao === "nao_enviado" || b.situacao === "enviado" || b.situacao === "protestado") && (
              <Button type="button" className="cel-bt danger" disabled={t.cancelando || det.isFetching} onClick={() => void t.cancelar(b)}>
                <Prohibit aria-hidden="true" />
                Cancelar boleto
              </Button>
            )}
          </div>
        )}

        {!podeImp ? (
          <p className="fin14-mudo" data-testid="boleto-sem-impressao">
            Você não tem permissão para imprimir este boleto, por isso o documento não é mostrado.
          </p>
        ) : det.isError && !det.data ? (
          <ErroCarregar q={det} oque="o boleto" />
        ) : det.isLoading || !det.data ? (
          <Spinner />
        ) : (
          <>
            <AvisoHomologacao
              texto={
                det.data.homologado
                  ? undefined
                  : "O layout deste banco ainda não foi conferido com arquivo real. Imprima e confira o código de barras no internet banking antes de entregar ao cliente."
              }
            />
            <div className="fin14-doc-wrap">
              <BoletoDocumento d={det.data} />
            </div>
          </>
        )}

        {estadoDaLista(eventos, false) === "erro" ? (
          <ErroCarregar q={eventos} oque="o histórico do boleto" />
        ) : (
          (eventos.data?.length ?? 0) > 0 && (
            <Secao titulo="Histórico">
              <div className="fin14-cartao">
                <ul className="fin-timeline">
                  {eventos.data?.map((e) => (
                    <li key={e.id}>
                      {NOME_EVENTO_BOLETO[e.acao] ?? e.acao}
                      <small>
                        {e.ator_nome} · {fmtDataHoraSeg(e.criado_em)}
                      </small>
                    </li>
                  ))}
                </ul>
              </div>
            </Secao>
          )
        )}
      </div>
    </Folha>
  );
}

function GerarBoletosFolha({ onFechar, onDone }: { onFechar: () => void; onDone: () => void }) {
  const g = useGerarBoletos(onDone);
  const limparEFechar = () => {
    g.limpar();
    onFechar();
  };
  const sujo = g.sel.length > 0;
  const fecharSeguro = useFecharComPergunta(sujo, limparEFechar);

  return (
    <>
      <Folha
        aberta
        titulo="Gerar boletos"
        onFechar={sujo ? fecharSeguro.pedir : limparEFechar}
        testid="folha-gerar-boletos"
        rodape={
          <>
            <Button type="button" className="cel-bt alto" onClick={sujo ? fecharSeguro.pedir : limparEFechar}>
              Cancelar
            </Button>
            <Button
              type="button"
              className="cel-bt primary alto"
              disabled={g.sel.length === 0 || g.ocupado}
              carregando={g.ocupado}
              onClick={() =>
                void g.gerarComConfirmacao((comLink) =>
                  comLink.map((e) => (
                    <span key={e.lancamento_id} style={{ display: "block", marginBottom: 8 }}>
                      {e.mensagem}
                    </span>
                  )),
                )
              }
              data-testid="confirmar-gerar-boletos"
            >
              Gerar {g.sel.length || ""} {plural(g.sel.length, "boleto", "boletos")}
            </Button>
          </>
        }
      >
        <span ref={fecharSeguro.ref} hidden />
        <div className="fin14-stack">
          <p className="fin14-mudo">Contas a receber em aberto cuja forma de pagamento emite boletos e que ainda não têm boleto.</p>
          {g.erros.length > 0 && (
            <ul className="fin14-pendencias" data-testid="erros-gerar">
              {g.erros.map((e) => (
                <li key={e.lancamento_id}>{e.mensagem}</li>
              ))}
            </ul>
          )}
          <CorpoDaLista
            q={g.lista}
            oque="os recebimentos"
            carregando={<EsqueletoLista linhas={3} />}
            vazio={
              g.itens.length === 0 ? (
                <Empty
                  title="Nada para gerar"
                  text="Nenhum recebimento em aberto com forma de pagamento de boleto e sem boleto."
                />
              ) : null
            }
          >
            {g.livres.length > 0 && (
              <label className="fin14-campo-check">
                <input
                  type="checkbox"
                  checked={g.sel.length === g.livres.length}
                  onChange={(e) => g.setSel(e.target.checked ? g.livres.map((i) => i.id) : [])}
                />
                <span>Selecionar todos ({g.livres.length})</span>
              </label>
            )}
            <ul className="cel-cartao cel-lista" aria-label="Recebimentos elegíveis">
              {g.itens.map((i) => (
                <li key={i.id} className="fin14-check-linha" data-testid="linha-elegivel">
                  <label className="fin14-check-alvo">
                    <input
                      type="checkbox"
                      className="fin14-check"
                      disabled={!!i.aviso}
                      aria-label={`Selecionar recebimento ${i.numero}`}
                      checked={g.sel.includes(i.id)}
                      onChange={(e) => g.setSel(e.target.checked ? [...g.sel, i.id] : g.sel.filter((x) => x !== i.id))}
                    />
                  </label>
                  <div className="fin14-check-texto">
                    <div className="fin14-check-topo">
                      <strong>{i.entidade_nome || i.descricao}</strong>
                      <span>{brl(i.saldo)}</span>
                    </div>
                    <span className="fin14-check-sub">
                      Recebimento nº {i.numero} · {i.descricao}
                      {i.parcelas > 1 ? ` (${i.parcela}/${i.parcelas})` : ""} · Vencimento {dataBRd(i.vencimento)}
                    </span>
                    {i.aviso && <span className="fin14-alerta">{i.aviso}</span>}
                  </div>
                </li>
              ))}
            </ul>
          </CorpoDaLista>
        </div>
        {g.confirmacao}
      </Folha>
      {fecharSeguro.node}
    </>
  );
}

function ConferirEmissaoFolha({
  boleto,
  codigo,
  erro,
  ocupado,
  aoMudarCodigo,
  aoVincular,
  onFechar,
}: {
  boleto: Boleto;
  codigo: string;
  erro: string;
  ocupado: boolean;
  aoMudarCodigo: (v: string) => void;
  aoVincular: () => void;
  onFechar: () => void;
}) {
  const idCod = useId();
  const sujo = codigo.trim().length > 0;
  const fecharSeguro = useFecharComPergunta(sujo, onFechar);

  return (
    <>
      <Folha
        aberta
        titulo="Foi registrado no banco"
        onFechar={sujo ? fecharSeguro.pedir : onFechar}
        rodape={
          <>
            <Button type="button" className="cel-bt alto" onClick={sujo ? fecharSeguro.pedir : onFechar}>
              Cancelar
            </Button>
            <Button type="button" className="cel-bt primary alto" disabled={!codigo.trim() || ocupado} carregando={ocupado} onClick={aoVincular} data-testid="boleto-conferi-vincular">
              Vincular
            </Button>
          </>
        }
      >
        <span ref={fecharSeguro.ref} hidden />
        <div className="fin14-stack">
          <p className="fin14-mudo">
            Procure o boleto nº {boleto.nosso_numero} no portal do banco e informe o código dele. O Nitrous consulta o banco antes de vincular.
          </p>
          <div className="fin14-campo">
            <label htmlFor={idCod}>Código do boleto no banco</label>
            <input id={idCod} value={codigo} onChange={(e) => aoMudarCodigo(e.target.value)} data-testid="boleto-conferi-codigo" />
            {erro && (
              <p className="fin14-erro" role="alert">
                {erro}
              </p>
            )}
          </div>
        </div>
      </Folha>
      {fecharSeguro.node}
    </>
  );
}
