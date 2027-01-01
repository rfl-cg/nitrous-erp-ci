// Promoções por e-mail no celular (CEL-16B): cota diária, lista filtrável, folha de detalhe, assistente em 4 etapas, relatório e públicos.
import {
  ChartBar,
  Copy,
  DotsThreeVertical,
  EnvelopeSimple,
  Pause,
  PencilSimple,
  Play,
  Plus,
  Prohibit,
  Trash,
  XCircle,
} from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { fmtDataHoraSeg } from "../../../lib/datas";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha, FolhaDeAcoes, FolhaDeFiltros, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, type AcaoTopo } from "../../../ui/celular/Topo";
import { AvisoAtualizar, ErroOpcoes } from "../../../ui/ErroCarregar";
import { BotoesPagina } from "../../../ui/Paginacao";
import { Button, Empty, Field, Select } from "../../../ui/ui";
import {
  controlesDaCampanha,
  dataLocalCampanha,
  percentual,
  POR_PAGINA_CAMPANHAS,
  SITUACOES_CAMPANHA,
  TOM_SITUACAO_CAMPANHA,
  useCampanhaAcoes,
  useCampanhasLista,
  type CampanhaMarketing,
  type SituacaoCampanha,
} from "../campanhas-regras";
import { descreverPublico } from "../publico-regras";
import { CampanhaEditorCelular } from "./CampanhaEditorCelular";
import { CampanhaRelatorioCelular } from "./CampanhaRelatorioCelular";
import { PublicoCelular } from "./PublicoCelular";
import "./marketing-celular.css";

export default function PromocoesCelular() {
  const nav = useNavigate();
  const st = useCampanhasLista();
  const [detalhe, setDetalhe] = useEstadoDaTela<CampanhaMarketing | null>("mk-camp:detalhe", null);
  const acoes = useCampanhaAcoes({ id: detalhe?.id ?? "", protegido: true });
  const [filtrosAbertos, setFiltrosAbertos] = useEstadoDaTela("mk-camp:filtros", false);
  const [maisAberto, setMaisAberto] = useEstadoDaTela("mk-camp:mais", false);
  // O rascunho guarda de qual filtro aplicado partiu: mudado na tela deitada, a folha aberta recomeça dele.
  const aplicado = `${st.situacao}|${st.periodo}`;
  const atual = { de: aplicado, situacao: st.situacao as SituacaoCampanha | "", periodo: st.periodo };
  const [guardado, setRascunho] = useEstadoDaTela("mk-camp:filtro", atual);
  const rascunho = guardado.de === aplicado ? guardado : atual;

  if (st.edicao) {
    return <CampanhaEditorCelular key={st.aberturaEdicao} inicial={st.edicao} abertura={st.aberturaEdicao} fechar={st.fecharEdicao} />;
  }
  if (st.relatorio) {
    return <CampanhaRelatorioCelular campanha={st.relatorio} abertura={st.aberturaRelatorio} fechar={st.fecharRelatorio} />;
  }

  const podeEditar = st.can("marketing.promocoes.editar");
  const podeEnviar = st.can("marketing.promocoes.enviar");
  const podeBloqueios = st.can("marketing.bloqueios.ver|marketing.bloqueios.editar");

  const itens = st.lista.data?.items ?? [];
  const total = st.lista.data?.total ?? 0;
  const detalheAtual = detalhe ? itens.find((x) => x.id === detalhe.id) ?? detalhe : null;

  const filtrosAtivos = (st.situacao ? 1 : 0) + (st.periodo !== "90" ? 1 : 0);

  const acoesTopo: [AcaoTopo?, AcaoTopo?] = [
    podeEditar ? { rotulo: "Nova promoção", icone: Plus, aoTocar: st.abrirNova, testid: "nova-promocao" } : undefined,
    podeBloqueios
      ? { rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setMaisAberto(true), abre: "dialog", testid: "mk-mais-acoes" }
      : undefined,
  ];

  const abrirFiltros = () => {
    setRascunho(atual);
    setFiltrosAbertos(true);
  };

  const acoesMais: AcaoDaFolha[] = podeBloqueios
    ? [
        {
          rotulo: "Descadastros e bloqueios",
          icone: Prohibit,
          aoTocar: () => void nav({ to: "/marketing/bloqueios" }),
        },
      ]
    : [];

  return (
    <div className="mk-cel">
      <Tela nome="mk-promocoes" topo={<Topo titulo="Promoções por e-mail" acoes={acoesTopo} />}>
        <ErroOpcoes q={st.resumo} oque="a cota de envios" />
        <AvisoAtualizar q={st.resumo} />

        {st.resumo.data && (
          <section className="cel-cartao mk-cel-cartao mk-cel-cota" aria-label="Cota da plataforma">
            <div className="mk-cel-cota-topo">
              <div>
                <strong>
                  Envios de hoje: {st.resumo.data.envios_hoje} de {st.resumo.data.limite_diario}
                </strong>
                <p className="mk-cel-texto">
                  Brevo · {st.resumo.data.reserva_sistema} reservados para e-mails do sistema · {st.resumo.data.na_fila} na fila da empresa
                </p>
              </div>
              <Button type="button" className="btn" aria-pressed={st.somenteFila} onClick={st.alternarFila}>
                {st.somenteFila ? "Ver todas" : "Ver fila"}
              </Button>
            </div>
            <progress max={st.resumo.data.limite_diario} value={st.resumo.data.envios_hoje} aria-label="Cota diária utilizada" />
            <dl className="mk-cel-metricas">
              <div>
                <dt>Enviados (30 dias)</dt>
                <dd>{st.resumo.data.enviados}</dd>
              </div>
              <div>
                <dt>Entregues</dt>
                <dd>{percentual(st.resumo.data.entregues, st.resumo.data.enviados)}</dd>
              </div>
              <div>
                <dt>Abertos (estimado)</dt>
                <dd>{percentual(st.resumo.data.abertos, st.resumo.data.entregues)}</dd>
              </div>
              <div>
                <dt>Cliques</dt>
                <dd>{percentual(st.resumo.data.cliques, st.resumo.data.entregues)}</dd>
              </div>
              <div>
                <dt>Descadastros</dt>
                <dd>{st.resumo.data.descadastros}</dd>
              </div>
            </dl>
          </section>
        )}

        {st.resumo.data?.pausa_motivo && (
          <p role="status" className="mk-cel-aviso mk-cel-aviso-perigo">
            <strong>Envios pausados pela plataforma.</strong> {st.resumo.data.pausa_motivo}
            {st.resumo.data.pausa_ate && ` Nova tentativa a partir de ${fmtDataHoraSeg(st.resumo.data.pausa_ate)}.`}
          </p>
        )}

        <Secao titulo="Campanhas">
          <div className="mk-cel-form">
            <BuscaCelular rotulo="Buscar promoção" valor={st.busca} aoMudar={st.mudarBusca} aoFiltrar={abrirFiltros} filtrosAtivos={filtrosAtivos} />
            <Pilulas
              rotulo="Situação da promoção"
              valor={st.situacao}
              aoEscolher={(v) => st.mudarSituacao(v)}
              opcoes={[
                { valor: "", rotulo: "Todas" },
                ...(Object.entries(SITUACOES_CAMPANHA) as [SituacaoCampanha, string][]).map(([valor, rotulo]) => ({ valor, rotulo })),
              ]}
            />
            {st.semRedeLista ? (
              <section className="cel-cartao mk-cel-cartao">
                <SemConexao detalhe="Conecte-se à internet para consultar as promoções por e-mail." />
                <Button type="button" className="cel-bt" onClick={() => void st.lista.refetch()}>
                  Tentar novamente
                </Button>
              </section>
            ) : (
              <ListaCelular
                consulta={st.lista}
                oque="as campanhas"
                rotulo="Promoções por e-mail"
                itens={itens}
                chave={(c) => c.id}
                vazio={
                  <Empty
                    icon={<EnvelopeSimple className="ic" />}
                    title="Nenhuma promoção encontrada."
                    text={podeEditar ? "Para criar, use «Nova promoção», no alto da tela." : undefined}
                  />
                }
                linha={(c) => {
                  const sit = c.situacao as SituacaoCampanha;
                  const data = dataLocalCampanha(c.concluida_em || c.iniciada_em || c.agendada_para || c.criado_em);
                  const publicoTxt = c.condicoes.length ? `${c.condicoes.length} condições` : "Todos com consentimento";
                  const destTxt = c.totais?.publico ? ` · ${c.totais.publico} destinatários` : "";
                  return (
                    <Linha
                      titulo={c.nome}
                      secundaria={`${c.assunto ? `${c.assunto} · ` : ""}${publicoTxt}${destTxt} · ${data}`}
                      situacao={{ texto: SITUACOES_CAMPANHA[sit] ?? c.situacao, tom: TOM_SITUACAO_CAMPANHA[sit] ?? "neutro" }}
                      seta
                      abreDialogo
                      aoTocar={() => setDetalhe(c)}
                      testid="linha-promocao"
                    />
                  );
                }}
              />
            )}
            {total > POR_PAGINA_CAMPANHAS && (
              <div className="mk-cel-paginacao">
                <BotoesPagina pagina={st.pagina} total={total} tamanho={POR_PAGINA_CAMPANHAS} paginar={st.setPagina} />
              </div>
            )}
          </div>
        </Secao>

        <Secao titulo="Públicos e segmentação">
          <PublicoCelular chave={`mk-publico-lista:${st.aberturaEdicao}:${st.aberturaRelatorio}`} />
        </Secao>
      </Tela>

      <FolhaDeFiltros
        aberta={filtrosAbertos}
        onFechar={() => setFiltrosAbertos(false)}
        onLimpar={() => {
          st.mudarSituacao("");
          st.mudarPeriodo("90");
          setFiltrosAbertos(false);
        }}
        onAplicar={() => {
          st.mudarSituacao(rascunho.situacao);
          st.mudarPeriodo(rascunho.periodo);
          setFiltrosAbertos(false);
        }}
      >
        <div className="mk-cel-form">
          <Field label="Situação">
            <Select
              value={rascunho.situacao}
              placeholder="Todas"
              options={Object.entries(SITUACOES_CAMPANHA).map(([value, label]) => ({ value, label }))}
              onChange={(e) => setRascunho({ ...rascunho, situacao: e.target.value as SituacaoCampanha | "" })}
            />
          </Field>
          <Field label="Período">
            <Select
              value={rascunho.periodo}
              options={[
                { value: "30", label: "30 dias" },
                { value: "90", label: "90 dias" },
                { value: "", label: "Todo o período" },
              ]}
              onChange={(e) => setRascunho({ ...rascunho, periodo: e.target.value })}
            />
          </Field>
        </div>
      </FolhaDeFiltros>

      <FolhaDeAcoes aberta={maisAberto} onFechar={() => setMaisAberto(false)} acoes={acoesMais} />

      {detalheAtual && (
        <Folha
          aberta
          titulo={detalheAtual.nome}
          onFechar={() => setDetalhe(null)}
          testid="mk-detalhe-promocao"
          rodape={
            <div className="mk-cel-rodape-coluna">
              {detalheAtual.situacao !== "rascunho" && (
                <Button
                  type="button"
                  className="cel-bt primary alto"
                  onClick={() => {
                    const alvo = detalheAtual;
                    setDetalhe(null);
                    st.abrirRelatorio(alvo);
                  }}
                >
                  <ChartBar className="ic" aria-hidden="true" />
                  Relatório
                </Button>
              )}
              {podeEditar && (detalheAtual.situacao === "rascunho" || detalheAtual.situacao === "agendada") && (
                <Button
                  type="button"
                  className={`cel-bt ${detalheAtual.situacao === "rascunho" ? "primary" : ""} alto`}
                  onClick={() => {
                    const alvo = detalheAtual;
                    setDetalhe(null);
                    st.abrirEdicao(alvo);
                  }}
                >
                  <PencilSimple className="ic" aria-hidden="true" />
                  Editar
                </Button>
              )}
            </div>
          }
        >
          <div className="mk-cel-form">
            <dl className="mk-cel-dl">
              <div>
                <dt>Situação</dt>
                <dd>{SITUACOES_CAMPANHA[detalheAtual.situacao as SituacaoCampanha] ?? detalheAtual.situacao}</dd>
              </div>
              {detalheAtual.assunto && (
                <div>
                  <dt>Assunto</dt>
                  <dd>{detalheAtual.assunto}</dd>
                </div>
              )}
              <div>
                <dt>Público</dt>
                <dd>
                  {descreverPublico(detalheAtual.condicoes, detalheAtual.combinar)}
                  {detalheAtual.totais?.publico ? ` · ${detalheAtual.totais.publico} destinatários` : ""}
                </dd>
              </div>
              <div>
                <dt>Data</dt>
                <dd>{dataLocalCampanha(detalheAtual.concluida_em || detalheAtual.iniciada_em || detalheAtual.agendada_para || detalheAtual.criado_em)}</dd>
              </div>
            </dl>

            {!!detalheAtual.totais?.publico && (
              <dl className="mk-cel-metricas">
                <div>
                  <dt>Enviados</dt>
                  <dd>{detalheAtual.totais.enviados}</dd>
                </div>
                <div>
                  <dt>Entregues</dt>
                  <dd>{detalheAtual.totais.entregues}</dd>
                </div>
                <div>
                  <dt>Abertos</dt>
                  <dd>{percentual(detalheAtual.totais.abertos, detalheAtual.totais.entregues)}</dd>
                </div>
                <div>
                  <dt>Cliques</dt>
                  <dd>{percentual(detalheAtual.totais.cliques, detalheAtual.totais.entregues)}</dd>
                </div>
                <div>
                  <dt>Descadastros</dt>
                  <dd>{detalheAtual.totais.descadastros}</dd>
                </div>
              </dl>
            )}

            {detalheAtual.pausa_motivo && <p className="mk-cel-aviso mk-cel-aviso-perigo">{detalheAtual.pausa_motivo}</p>}

            <div className="mk-cel-botoes">
              {podeEnviar &&
                controlesDaCampanha(detalheAtual.situacao).map((v) => (
                  <Button
                    key={v}
                    type="button"
                    className={`btn ${v === "cancelar" ? "danger" : ""}`}
                    disabled={acoes.ocupado}
                    onClick={() => void acoes.executar(detalheAtual.id, v, () => setDetalhe(null), detalheAtual)}
                  >
                    {v === "pausar" ? <Pause className="ic" aria-hidden="true" /> : v === "retomar" ? <Play className="ic" aria-hidden="true" /> : <XCircle className="ic" aria-hidden="true" />}
                    {{ pausar: "Pausar", retomar: "Retomar", cancelar: "Cancelar envio" }[v]}
                  </Button>
                ))}
              {podeEditar && (
                <>
                  <Button type="button" className="btn" disabled={acoes.ocupado} onClick={() => void acoes.executar(detalheAtual.id, "duplicar", () => setDetalhe(null))}>
                    <Copy className="ic" aria-hidden="true" />
                    Duplicar
                  </Button>
                  {detalheAtual.iniciada_em && (
                    <Button type="button" className="btn" disabled={acoes.ocupado} onClick={() => void acoes.executar(detalheAtual.id, "nao-abriu", () => setDetalhe(null))}>
                      <Copy className="ic" aria-hidden="true" />
                      Duplicar para quem não abriu
                    </Button>
                  )}
                  {detalheAtual.situacao === "rascunho" && (
                    <Button type="button" className="btn danger" disabled={acoes.ocupado} onClick={() => void acoes.executar(detalheAtual.id, "excluir", () => setDetalhe(null))}>
                      <Trash className="ic" aria-hidden="true" />
                      Excluir
                    </Button>
                  )}
                </>
              )}
            </div>
          </div>
        </Folha>
      )}
      {acoes.confirmNode}
    </div>
  );
}
