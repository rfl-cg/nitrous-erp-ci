// Jornadas por gatilho no celular (CEL-16B): busca, pílulas de gatilho, lista, detalhe com ativação/desativação protegida e folha de edição.
import { Lightning, PencilSimple, Play, Plus, Stop } from "@phosphor-icons/react";
import { useRef } from "react";
import { FUSO_BRASILIA, fmtDataHoraCurta } from "../../../lib/datas";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { ErroOpcoes } from "../../../ui/ErroCarregar";
import { BotoesPagina } from "../../../ui/Paginacao";
import { Button, Empty, Field, Input, InputInteiro, Select } from "../../../ui/ui";
import {
  descricaoDoGatilho,
  GATILHOS_JORNADA,
  percentualJornada,
  POR_PAGINA_JORNADAS,
  useJornadaAcoes,
  useJornadaEditor,
  useJornadas,
  type GatilhoJornada,
  type JornadaMarketing,
  type RascunhoJornada,
} from "../jornadas-regras";
import "./marketing-celular.css";

export default function JornadasCelular() {
  const st = useJornadas();
  const [detalhe, setDetalhe] = useEstadoDaTela<JornadaMarketing | null>("mk-jorn:detalhe", null);
  const acoes = useJornadaAcoes({ id: detalhe?.id ?? "", protegido: true });

  const podeEditar = st.can("marketing.promocoes.editar");
  const podeEnviar = st.can("marketing.promocoes.enviar");

  const itens = st.lista.data?.items ?? [];
  const total = st.lista.data?.total ?? 0;
  const detalheAtual = detalhe ? itens.find((x) => x.id === detalhe.id) ?? detalhe : null;

  return (
    <div className="mk-cel">
      <Tela
        nome="mk-jornadas"
        topo={
          <Topo
            titulo="Jornadas por gatilho"
            acoes={podeEditar ? [{ rotulo: "Nova jornada", icone: Plus, aoTocar: st.abrirNova, testid: "nova-jornada" }] : undefined}
          />
        }
      >
        <div className="mk-jornadas mk-cel-form">
        <section className="cel-cartao mk-cel-cartao">
          <p className="mk-cel-texto">
            E-mails automáticos de relacionamento no aniversário, após a compra e na inatividade do cliente, enviados apenas para quem aceitou receber, fora dos bloqueios e entre 08:00 e 20:00.
          </p>
        </section>

        <BuscaCelular rotulo="Buscar jornada" valor={st.busca} aoMudar={st.mudarBusca} />

        <Pilulas
          rotulo="Gatilho"
          valor={st.gatilho}
          aoEscolher={(v) => st.mudarGatilho(v)}
          opcoes={[
            { valor: "", rotulo: "Todos" },
            { valor: "aniversario", rotulo: "Aniversário" },
            { valor: "pos_venda", rotulo: "Pós-venda" },
            { valor: "reativacao", rotulo: "Reativação" },
          ]}
        />

        {st.semRede ? (
          <section className="cel-cartao mk-cel-cartao">
            <SemConexao detalhe="Conecte-se à internet para consultar as jornadas por gatilho." />
            <Button type="button" className="cel-bt" onClick={() => void st.lista.refetch()}>
              Tentar novamente
            </Button>
          </section>
        ) : (
          <ListaCelular
            consulta={st.lista}
            oque="as jornadas"
            rotulo="Jornadas por gatilho"
            itens={itens}
            chave={(j) => j.id}
            vazio={
              <Empty
                icon={<Lightning className="ic" />}
                title="Nenhuma jornada encontrada."
                text={podeEditar ? "Para criar, use «Nova jornada», no alto da tela." : undefined}
              />
            }
            linha={(j) => (
              <Linha
                titulo={j.nome}
                secundaria={`${descricaoDoGatilho(j)} · Modelo: ${j.campanha_modelo_nome || "—"}`}
                situacao={{ texto: j.ativa ? "Ativa" : "Desativada", tom: j.ativa ? "sucesso" : "neutro" }}
                seta
                abreDialogo
                aoTocar={() => setDetalhe(j)}
                testid="linha-jornada"
              />
            )}
          />
        )}

        {total > POR_PAGINA_JORNADAS && (
          <div className="mk-cel-paginacao">
            <BotoesPagina pagina={st.pagina} total={total} tamanho={POR_PAGINA_JORNADAS} paginar={st.setPagina} />
          </div>
        )}
        </div>
      </Tela>

      {detalheAtual && (
        <Folha
          aberta
          titulo={detalheAtual.nome}
          onFechar={() => setDetalhe(null)}
          testid="mk-detalhe-jornada"
          rodape={
            <div className="mk-cel-rodape-coluna">
              {podeEnviar && (
                <Button
                  type="button"
                  className={`cel-bt ${detalheAtual.ativa ? "danger" : "primary"} alto`}
                  disabled={acoes.ocupado}
                  carregando={acoes.ocupado}
                  onClick={() => void acoes.alternar(detalheAtual, () => setDetalhe(null))}
                >
                  {detalheAtual.ativa ? <Stop className="ic" aria-hidden="true" /> : <Play className="ic" aria-hidden="true" />}
                  {detalheAtual.ativa ? "Desativar" : "Ativar"}
                </Button>
              )}
              {podeEditar && (
                <Button
                  type="button"
                  className="cel-bt alto"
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
                <dd>{detalheAtual.ativa ? "Ativa" : "Desativada"}</dd>
              </div>
              <div>
                <dt>Gatilho</dt>
                <dd>{descricaoDoGatilho(detalheAtual)}</dd>
              </div>
              <div>
                <dt>Promoção modelo</dt>
                <dd>{detalheAtual.campanha_modelo_nome || "—"}</dd>
              </div>
              <div>
                <dt>Intervalo mínimo por cliente</dt>
                <dd>
                  {detalheAtual.silencio_dias} {detalheAtual.silencio_dias === 1 ? "dia" : "dias"}
                </dd>
              </div>
              {detalheAtual.ultima_rodada_em && (
                <div>
                  <dt>Última rodada</dt>
                  <dd>{fmtDataHoraCurta(detalheAtual.ultima_rodada_em, FUSO_BRASILIA)}</dd>
                </div>
              )}
            </dl>

            {detalheAtual.ultimo_erro && (
              <p role="alert" className="mk-cel-aviso mk-cel-aviso-perigo">
                {detalheAtual.ultimo_erro}
              </p>
            )}

            <dl className="mk-cel-metricas">
              <div>
                <dt>Participantes</dt>
                <dd>{detalheAtual.disparos}</dd>
              </div>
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
                <dd>{percentualJornada(detalheAtual.totais.abertos, detalheAtual.totais.entregues)}</dd>
              </div>
              <div>
                <dt>Cliques</dt>
                <dd>{percentualJornada(detalheAtual.totais.cliques, detalheAtual.totais.entregues)}</dd>
              </div>
              <div>
                <dt>Descadastros</dt>
                <dd>{detalheAtual.totais.descadastros}</dd>
              </div>
            </dl>
          </div>
        </Folha>
      )}

      {st.edicao && <EditorJornadaFolha key={st.abertura} inicial={st.edicao} abertura={st.abertura} fechar={st.fecharEdicao} />}
      {acoes.confirmNode}
    </div>
  );
}

function EditorJornadaFolha({
  inicial,
  abertura,
  fechar,
}: {
  inicial: RascunhoJornada & { id?: string; ativa?: boolean };
  abertura: number;
  fechar: () => void;
}) {
  const saidaRef = useRef<(() => void) | null>(null);
  const ed = useJornadaEditor({
    inicial,
    abertura,
    protegido: true,
    fechar: () => {
      saidaRef.current?.();
      fechar();
    },
  });
  const pergunta = useFecharComPergunta(ed.sujo, ed.descartar);
  saidaRef.current = pergunta.liberar;

  const titulo = inicial.id ? "Editar jornada" : "Nova jornada";

  return (
    <>
      <Folha
        aberta
        titulo={titulo}
        onFechar={pergunta.pedir}
        testid="mk-folha-jornada"
        rodape={
          <>
            <Button type="button" className="cel-bt alto" onClick={pergunta.pedir}>
              Cancelar
            </Button>
            <Button
              type="button"
              className="cel-bt primary alto"
              disabled={!ed.pronto || ed.salvando}
              carregando={ed.salvando}
              onClick={() => void ed.salvar()}
            >
              Salvar jornada
            </Button>
          </>
        }
      >
        <span ref={pergunta.ref} hidden />
        <form
          className="mk-cel-form"
          aria-label={titulo}
          onSubmit={(e) => {
            e.preventDefault();
            if (ed.pronto) void ed.salvar();
          }}
        >
          <Field label="Nome" req>
            <Input value={ed.form.nome} maxLength={100} required onChange={(e) => ed.setForm({ ...ed.form, nome: e.target.value })} />
          </Field>
          <Field label="Gatilho">
            <Select
              value={ed.form.gatilho}
              options={GATILHOS_JORNADA}
              disabled={ed.ligada}
              onChange={(e) =>
                ed.setForm({
                  ...ed.form,
                  gatilho: e.target.value as GatilhoJornada,
                  dias: e.target.value === "aniversario" ? 0 : ed.form.dias || 7,
                })
              }
            />
          </Field>
          {ed.usaDias && (
            <Field label={ed.form.gatilho === "pos_venda" ? "Dias depois da compra" : "Dias sem comprar"} req>
              <InputInteiro min={1} max={3650} disabled={ed.ligada} value={ed.form.dias || null} onChange={(n) => ed.setForm({ ...ed.form, dias: n ?? 0 })} />
            </Field>
          )}
          <Field label="Intervalo mínimo por cliente (dias)">
            <InputInteiro min={0} max={365} disabled={ed.ligada} value={ed.form.silencio_dias} onChange={(n) => ed.setForm({ ...ed.form, silencio_dias: n ?? 0 })} />
          </Field>
          <Field label="Promoção modelo" req>
            <Select
              value={ed.form.campanha_modelo_id}
              placeholder="Selecione"
              required
              disabled={ed.ligada}
              options={(ed.modelos.data?.items ?? []).map((c) => ({ value: c.id, label: c.nome }))}
              onChange={(e) => ed.setForm({ ...ed.form, campanha_modelo_id: e.target.value })}
            />
          </Field>
          <ErroOpcoes q={ed.modelos} oque="as promoções modelo" compacto />
          {ed.ligada && (
            <p role="status" className="mk-cel-aviso">
              A jornada está ativa: apenas o nome pode ser alterado. Desative para alterar o gatilho, os dias, o intervalo ou o modelo.
            </p>
          )}
          <p className="mk-cel-texto">
            O assunto, o remetente e o conteúdo vêm da promoção modelo (crie ou ajuste em Promoções por e-mail); o público dela é ignorado, pois o gatilho define os destinatários.
            {ed.form.gatilho === "aniversario" && " Quem nasceu em 29/02 recebe em 28/02 nos anos que não são bissextos."} A ativação da jornada não envia mensagens retroativas: apenas gatilhos a partir da ativação.
          </p>
        </form>
      </Folha>
      {pergunta.node}
    </>
  );
}
