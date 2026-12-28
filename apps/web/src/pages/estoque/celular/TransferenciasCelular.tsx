// Lista e detalhe de transferências no celular (CEL-12): estados (em trânsito, recebida, parcial/divergência, cancelada),
// uma ação principal por estado, recebimento com conferência parcial e motivo, cancelamento, NF-e e impressão.
import { ArrowsLeftRight, DotsThreeVertical, Funnel, Plus, Printer, Receipt, XCircle } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useId, useState } from "react";
import { diaISO } from "../../../lib/datas";
import { imprimirDocumento } from "../../../lib/documentos";
import { doEndereco, periodoDoEndereco } from "../../../lib/filtro-endereco";
import { brl, dataHoraBR, digits } from "../../../lib/format";
import { useFormatosGerais } from "../../../lib/gerais";
import { useLojas } from "../../../lib/listas-apoio";
import { OQUE } from "../../../lib/nomes-apoio";
import { comUnidade, parseNum } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { api, useCan } from "../../../lib/session";
import { useListaPaginada } from "../../../lib/useListaPaginada";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { RAIZ_CAMADA, useIrParaErro } from "../../../lib/ir-para-erro";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { Folha, FolhaDeAcoes, FolhaDeFiltros, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Linha, type Tom } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular, porData } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroApoio, ErroCarregar } from "../../../ui/ErroCarregar";
import { LinhaProduto } from "../../../ui/LinhaProduto";
import { Button, Spinner } from "../../../ui/ui";
import { periodoDoMes, VazioPeriodo } from "../comum";
import { useTransferencias } from "../transferenciasRegras";
import { EstadoSemConexao, FiltroPeriodoCelular } from "./comum-celular";
import "../../../ui/celular/ficha.css";
import "./estoque-celular.css";
import type { Schemas } from "@nitrous/api-client";

const SITUACAO: Record<string, { rotulo: string; tom: Tom; classe: string }> = {
  em_transito: { rotulo: "Em trânsito", tom: "aviso", classe: "s-wait" },
  recebida: { rotulo: "Recebida", tom: "sucesso", classe: "s-ok" },
  recebida_com_divergencia: { rotulo: "Recebida com divergência", tom: "aviso", classe: "s-wait" },
  cancelada: { rotulo: "Cancelada", tom: "perigo", classe: "s-cancel" },
  concluida: { rotulo: "Concluída", tom: "sucesso", classe: "s-ok" },
};

export default function TransferenciasCelular() {
  const fmt = useFormatosGerais();
  const can = useCan();
  const lojas = useLojas();
  const nav = useNavigate();
  const { periodo, setPeriodo, f, setF, aberto, setAberto, det, falhaDetalhe, fechar, recebendo, setRecebendo, conf, setConf, falta, setFalta, erros, gerarNFe, gerandoNFe, receber, recebendoAgora, cancelar, cancelandoAgora, confirmNode } = useTransferencias({
    periodo: () => periodoDoEndereco() ?? periodoDoMes(),
    filtros: () => ({ origem: doEndereco("origem") || doEndereco("loja"), destino: doEndereco("destino"), codigo: doEndereco("codigo") }),
    aberto: () => doEndereco("abrir") || null,
    protegido: true,
  });
  const { origem, destino, codigo } = f;
  const setOrigem = (v: string) => setF((a) => ({ ...a, origem: v }));
  const setDestino = (v: string) => setF((a) => ({ ...a, destino: v }));
  const setCodigo = (v: string) => setF((a) => ({ ...a, codigo: v }));
  const [situacaoFiltro, setSituacaoFiltro] = useEstadoDaTela("transferencias:situacao", "");
  const [filtrosAbertos, setFiltrosAbertos] = useEstadoDaTela("transferencias:filtros-abertos", false);
  const [maisDetalhe, setMaisDetalhe] = useState(false);
  const irParaErro = useIrParaErro(".est-erro", RAIZ_CAMADA);

  const idOrigem = useId();
  const idDestino = useId();
  const idFalta = useId();

  const consulta = {
    loja_origem_id: origem || undefined,
    loja_destino_id: destino || undefined,
    codigo: digits(codigo) || undefined,
    de: periodo.de || undefined,
    ate: periodo.ate || undefined,
    situacao: (situacaoFiltro || undefined) as "em_transito" | undefined,
  };
  const q = useListaPaginada(["transferencias-cel", consulta], (page, per_page) => api.call(api.client.GET("/transferencias", { params: { query: { ...consulta, page, per_page } } })));
  const detalhe = det.data?.id === aberto ? det.data : undefined;
  const confirmarRecebimento = async () => {
    if (!detalhe) return;
    await receber(detalhe.id, detalhe.itens ?? []);
    irParaErro();
  };

  const itens = q.data?.items ?? [];
  // «nunca» só sem filtro: com um código ou uma loja sem resultado, a busca tem de continuar na tela
  const nunca = q.data !== undefined && !q.data.ultimo_em && itens.length === 0 && !origem && !destino && !codigo;
  const semRede = !q.data && (q.isPaused || (q.isError && ehErroDeRede(q.error)));
  const filtrosAtivos = (origem ? 1 : 0) + (destino ? 1 : 0);

  // Uma ação principal por estado na folha do detalhe
  const montarRodapeDetalhe = () => {
    if (!detalhe) return null;
    const emTransito = detalhe.situacao === "em_transito";
    const podeCriar = can("estoque.transferencias.criar");
    const podeNfe = can("fiscal.notas.criar");
    const outras: AcaoDaFolha[] = [];
    if (emTransito && podeCriar) {
      outras.push({ rotulo: "Cancelar transferência", icone: XCircle, perigo: true, aoTocar: () => void cancelar(detalhe.id) });
    }
    if (podeNfe && (emTransito || detalhe.situacao === "cancelada")) {
      outras.push({ rotulo: "Gerar NF-e de transferência", icone: Receipt, aoTocar: () => void gerarNFe(detalhe.id) });
    }
    outras.push({ rotulo: "Imprimir", icone: Printer, aoTocar: () => imprimirDocumento() });

    const btMais = outras.length > 0 && (
      <button type="button" className="cel-topo-bt cel-ficha-mais" aria-label="Mais ações" aria-haspopup="dialog" onClick={() => setMaisDetalhe(true)}>
        <DotsThreeVertical aria-hidden="true" weight="bold" />
      </button>
    );

    if (emTransito && podeCriar) {
      return (
        <>
          <RodapeTarefa
            secundaria={recebendo ? { rotulo: "Voltar", aoTocar: () => setRecebendo(false) } : undefined}
            acao={
              recebendo
                ? {
                    rotulo: "Confirmar recebimento",
                    rotuloCarregando: "Recebendo…",
                    carregando: recebendoAgora,
                    aoTocar: confirmarRecebimento,
                    testid: "confirmar-recebimento",
                  }
                : {
                    rotulo: "Receber transferência",
                    aoTocar: () => setRecebendo(true),
                    testid: "receber-transferencia",
                  }
            }
          >
            {!recebendo && btMais}
          </RodapeTarefa>
          <FolhaDeAcoes aberta={maisDetalhe} onFechar={() => setMaisDetalhe(false)} acoes={outras} />
        </>
      );
    }
    if (podeNfe && detalhe.situacao !== "cancelada") {
      return (
        <>
          <RodapeTarefa
            acao={{
              rotulo: "Gerar NF-e de transferência",
              rotuloCarregando: "Gerando…",
              carregando: gerandoNFe,
              aoTocar: () => gerarNFe(detalhe.id),
              testid: "gerar-nfe-transferencia",
            }}
          >
            {btMais}
          </RodapeTarefa>
          <FolhaDeAcoes aberta={maisDetalhe} onFechar={() => setMaisDetalhe(false)} acoes={outras} />
        </>
      );
    }
    return (
      <RodapeTarefa
        acao={{
          rotulo: "Imprimir",
          icone: Printer,
          aoTocar: () => imprimirDocumento(),
        }}
      />
    );
  };

  return (
    <div className="est-cel">
      {confirmNode}
      <Tela
        nome="estoque-transferencias"
        topo={
          <Topo
            titulo="Transferências"
            subtitulo={periodo.rotulo}
            aoTocarSubtitulo={() => setFiltrosAbertos(true)}
            aoVoltar={() => window.history.back()}
            acoes={[
              can("estoque.transferencias.criar")
                ? { rotulo: "Nova transferência", icone: Plus, aoTocar: () => void nav({ to: "/estoque/transferencias/nova" }) }
                : undefined,
              { rotulo: "Filtrar transferências", icone: Funnel, aoTocar: () => setFiltrosAbertos(true) },
            ]}
          />
        }
      >
        <ErroApoio consultas={[[lojas, OQUE.lojas]]} />
        {!nunca && (
          <>
            <BuscaCelular
              rotulo="Buscar por código"
              valor={codigo}
              aoMudar={setCodigo}
              aoFiltrar={() => setFiltrosAbertos(true)}
              filtrosAtivos={filtrosAtivos}
            />
            <div className="est-pilulas">
              <Pilulas
                rotulo="Situação"
                valor={situacaoFiltro}
                aoEscolher={setSituacaoFiltro}
                opcoes={[
                  { valor: "", rotulo: "Todas" },
                  { valor: "em_transito", rotulo: "Em trânsito" },
                  { valor: "recebida", rotulo: "Recebidas" },
                  { valor: "recebida_com_divergencia", rotulo: "Com divergência" },
                  { valor: "cancelada", rotulo: "Canceladas" },
                ]}
              />
            </div>
          </>
        )}

        {semRede ? (
          <EstadoSemConexao aoTentar={() => void q.refetch()} />
        ) : (
          <ListaCelular
            consulta={q}
            oque="as transferências"
            rotulo="Transferências"
            itens={itens}
            chave={(t) => t.id}
            grupos={porData((t: Schemas["Transferencia"]) => diaISO(t.criado_em))}
            paginacao={q}
            vazio={
              nunca ? (
                <div className="empty-card">
                  <div className="ico">
                    <ArrowsLeftRight className="ic" />
                  </div>
                  <h3>Transfira estoque entre suas lojas</h3>
                  <p>A loja de origem registra a saída e a loja de destino recebe, com histórico nas movimentações dos dois lados.</p>
                  {can("estoque.transferencias.criar") && (
                    <div className="btns">
                      <Button className="cel-bt primary" onClick={() => void nav({ to: "/estoque/transferencias/nova" })}>
                        Fazer a primeira transferência
                      </Button>
                    </div>
                  )}
                </div>
              ) : (
                <VazioPeriodo
                  periodo={periodo}
                  ultimoEm={q.data?.ultimo_em}
                  oque="transferência"
                  artigo="a"
                  onVer={setPeriodo}
                  icon={<ArrowsLeftRight className="ic" />}
                />
              )
            }
            linha={(t) => {
              const info = SITUACAO[t.situacao] ?? { rotulo: t.situacao, tom: "neutro" as Tom };
              const sec = [`${t.loja_origem_nome} → ${t.loja_destino_nome}`, t.nfe ? `NF-e ${t.nfe}` : ""].filter(Boolean).join(" · ");
              return (
                <Linha
                  titulo={`Transferência nº ${t.numero}`}
                  secundaria={sec}
                  valor={t.total ? brl(t.total) : undefined}
                  situacao={{ texto: info.rotulo, tom: info.tom }}
                  aoTocar={() => setAberto(t.id)}
                  abreDialogo
                />
              );
            }}
          />
        )}
      </Tela>

      <FolhaDeFiltros
        aberta={filtrosAbertos}
        titulo="Filtrar transferências"
        onFechar={() => setFiltrosAbertos(false)}
        onLimpar={() => {
          setPeriodo(periodoDoMes());
          setOrigem("");
          setDestino("");
          setCodigo("");
          setSituacaoFiltro("");
        }}
        onAplicar={() => setFiltrosAbertos(false)}
        rotuloAplicar="Aplicar filtros"
      >
        <div className="est-filtros">
          <FiltroPeriodoCelular valor={periodo} aoMudar={setPeriodo} />
          <div className="est-campo">
            <label htmlFor={idOrigem}>Loja de origem</label>
            <select id={idOrigem} value={origem} onChange={(e) => setOrigem(e.target.value)}>
              <option value="">Todas</option>
              {(lojas.data ?? []).map((l) => (
                <option key={l.id} value={l.id}>
                  {l.nome}
                </option>
              ))}
            </select>
          </div>
          <div className="est-campo">
            <label htmlFor={idDestino}>Loja de destino</label>
            <select id={idDestino} value={destino} onChange={(e) => setDestino(e.target.value)}>
              <option value="">Todas</option>
              {(lojas.data ?? []).map((l) => (
                <option key={l.id} value={l.id}>
                  {l.nome}
                </option>
              ))}
            </select>
          </div>
        </div>
      </FolhaDeFiltros>

      <Folha
        aberta={!!aberto}
        titulo={detalhe ? `Transferência nº ${detalhe.numero}` : "Transferência"}
        onFechar={fechar}
        testid="folha-transferencia"
        rodape={montarRodapeDetalhe()}
      >
        {det.isLoading && !detalhe && <Spinner />}
        {falhaDetalhe && <ErroCarregar q={det} oque="a transferência" />}
        {detalhe && (
          <div className="est-filtros">
            <p className="est-mudo">
              <strong>{detalhe.loja_origem_nome}</strong> → <strong>{detalhe.loja_destino_nome}</strong>
              <br />
              {dataHoraBR(detalhe.criado_em)} · {detalhe.feito_por}
            </p>
            <div className="est-selos">
              <span className={`status ${SITUACAO[detalhe.situacao]?.classe ?? "s-draft"}`} data-testid="situacao-detalhe">
                {SITUACAO[detalhe.situacao]?.rotulo ?? detalhe.situacao}
              </span>
            </div>

            <div className="cel-cartao">
              <ul className="lp-lista" aria-label={`Itens da transferência nº ${detalhe.numero}`}>
                {detalhe.itens?.map((it, idx) => {
                  const ord = it.ordem ?? idx;
                  const c = conf[ord];
                  const parcial = !!it.qtd_recebida && it.qtd_recebida !== it.quantidade;
                  const difDigitada = c && c.qtd !== "" && parseNum(c.qtd) !== parseNum(it.quantidade);
                  const idQtdRec = `tr-rec-${ord}`;
                  const idMotRec = `tr-mot-${ord}`;
                  return (
                    <LinhaProduto
                      key={it.ordem ?? it.item_id}
                      foto={it.foto_id}
                      nome={it.nome}
                      colunas={[
                        { titulo: "Enviado", valor: comUnidade(fmt.qtd(it.quantidade), it.unidade) },
                        parcial ? { titulo: "Recebido", valor: comUnidade(fmt.qtd(it.qtd_recebida!), it.unidade), tom: "aviso" } : false,
                        !!it.custo_unit && { titulo: "Custo", valor: fmt.valorUnit(it.custo_unit) },
                        !!it.subtotal && { titulo: "Total", valor: brl(it.subtotal) },
                      ]}
                    >
                      {parcial && (
                        <p className="est-erro" data-testid="divergencia-item">
                          Recebido parcial: {fmt.qtd(it.qtd_recebida!)} de {fmt.qtd(it.quantidade)}
                          {it.motivo ? ` · ${it.motivo}` : ""}
                        </p>
                      )}
                      {recebendo && (
                        <div className="est-conf-item">
                          <div className="est-campo">
                            <label htmlFor={idQtdRec}>Quantidade recebida</label>
                            <input
                              id={idQtdRec}
                              inputMode="decimal"
                              placeholder={fmt.qtd(it.quantidade)}
                              value={c?.qtd ?? ""}
                              onChange={(e) => setConf({ ...conf, [ord]: { qtd: e.target.value, motivo: c?.motivo ?? "" } })}
                              data-testid="qtd-recebida"
                            />
                          </div>
                          {difDigitada && (
                            <div className="est-campo">
                              <label htmlFor={idMotRec}>Motivo da diferença</label>
                              <input
                                id={idMotRec}
                                placeholder="Informe o motivo da diferença"
                                value={c?.motivo ?? ""}
                                onChange={(e) => setConf({ ...conf, [ord]: { qtd: c?.qtd ?? "", motivo: e.target.value } })}
                                data-testid="motivo-recebimento"
                              />
                            </div>
                          )}
                          {erros[`ordem.${ord}.qtd_recebida`] && <p className="est-erro" role="alert">{erros[`ordem.${ord}.qtd_recebida`]}</p>}
                          {erros[`ordem.${ord}.motivo`] && <p className="est-erro" role="alert">Informe o motivo da diferença.</p>}
                        </div>
                      )}
                    </LinhaProduto>
                  );
                })}
              </ul>
            </div>

            {recebendo && (
              <div className="est-campo">
                <label htmlFor={idFalta}>Em caso de falta de mercadoria</label>
                <select id={idFalta} value={falta} onChange={(e) => setFalta(e.target.value as "perda" | "devolver_origem")}>
                  <option value="perda">Registrar como perda</option>
                  <option value="devolver_origem">Devolver à loja de origem</option>
                </select>
                <span className="est-campo-ajuda">Perda permanece baixado da origem; devolver retorna ao saldo da origem.</span>
              </div>
            )}

            {detalhe.total && (
              <dl className="est-totais">
                <div className="est-total-linha">
                  <dt>Total</dt>
                  <dd>{brl(detalhe.total)}</dd>
                </div>
              </dl>
            )}
            {detalhe.observacoes && (
              <div className="est-grupo">
                <span className="est-rotulo">Observações internas</span>
                <p className="est-mudo" style={{ whiteSpace: "pre-wrap" }}>
                  {detalhe.observacoes}
                </p>
              </div>
            )}
            {cancelandoAgora && <Spinner />}
          </div>
        )}
      </Folha>
    </div>
  );
}
