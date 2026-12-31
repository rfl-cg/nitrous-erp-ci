// Assistente de Promoção por e-mail no celular (CEL-16B): as quatro etapas sobre os `Passos`. A revisão segue o desenho
// `campanha.webp` e mostra público, contagem e exclusões; o envio sempre pergunta antes.
import { EnvelopeSimple, FloppyDisk, Trash, Users } from "@phosphor-icons/react";
import { useEffect, useRef } from "react";
import { FUSO_BRASILIA, dataCurta, deInputDataHora, fmtDataHoraSeg } from "../../../lib/datas";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { OQUE } from "../../../lib/nomes-apoio";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { Passos, type Passo } from "../../../ui/celular/Passos";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Secao } from "../../../ui/celular/Secao";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../../ui/ErroCarregar";
import { Button, Field, Input, Select } from "../../../ui/ui";
import { EditarBlocoCampanha, PreviaCampanha } from "../Campanhas";
import { ETAPAS_CAMPANHA, TIPOS_BLOCO, useCampanhaEditor, type RascunhoCampanha } from "../campanhas-regras";
import { descreverPublico, resumoExclusoesPublico } from "../publico-regras";
import { PublicoCelular } from "./PublicoCelular";
import "../marketing.css";
import "./marketing-celular.css";

export function CampanhaEditorCelular({
  inicial,
  abertura,
  fechar,
}: {
  inicial: RascunhoCampanha & { id?: string };
  abertura: number;
  fechar: () => void;
}) {
  const ed = useCampanhaEditor({ inicial, abertura, fechar, celular: true });
  // Na primeira etapa o «voltar» sai da promoção (perguntando); nas outras ele desce uma etapa (`Passos`).
  const saida = useFecharComPergunta(ed.sujo, ed.cancelarEFechar, ed.passo === 0);
  const [testeAberto, setTesteAberto] = useEstadoDaTela(`mk-camp-ed:${abertura}:teste`, false);

  const nomeRef = useRef<HTMLInputElement>(null);
  const quandoRef = useRef<HTMLInputElement>(null);
  const publicoRef = useRef<HTMLDivElement>(null);

  const bloco = ed.blocos[ed.selecionado];
  const podeEnviar = ed.can("marketing.promocoes.enviar");

  // Todo caminho que sai de uma etapa para trás (linhas da revisão, «Voltar», Voltar do aparelho) passa por aqui:
  // voltar com a gravação lenta não envia.
  const irPara = (passo: number) => {
    if (passo < ed.passo) ed.abortar();
    ed.setPasso(passo);
  };

  // Sair da rota (sino, atalho) com a gravação lenta também não envia. Girar o aparelho troca a vista e não muda a rota.
  const { abortar } = ed;
  useEffect(() => {
    const rota = window.location.pathname;
    return () => {
      if (window.location.pathname !== rota) abortar();
    };
  }, [abortar]);

  const salvarRascunho = () => {
    if (!ed.dados.nome.trim()) {
      irPara(0);
      nomeRef.current?.focus();
      ed.setErro("Informe o nome da promoção.");
      return Promise.resolve();
    }
    return ed.executar({ fechar: true });
  };

  const lojaSelecionada = ed.lojas.data?.find((l) => l.id === ed.dados.loja_id)?.nome ?? "Loja ativa";
  const contagem = ed.contagemRevisao.data;

  const faltaPublico = !ed.dados.nome.trim()
    ? { texto: "Informe o nome da promoção", ir: () => nomeRef.current?.focus() }
    : !ed.condicoesProntas
      ? { texto: "Complete as condições do público", ir: () => publicoRef.current?.scrollIntoView({ block: "start" }) }
      : null;

  const faltaEnvio =
    ed.modo === "agendar" && !ed.quando
      ? { texto: "Informe a data e a hora", ir: () => quandoRef.current?.focus() }
      : null;

  // Sem o público conferido não há envio: a confirmação mostra a contagem e as exclusões.
  const faltaRevisao = !podeEnviar
    ? null
    : ed.contagemRevisao.isError
      ? { texto: "Recarregar o público", ir: () => void ed.contagemRevisao.refetch() }
      : !contagem || ed.contagemRevisao.isFetching
        ? { texto: "Calculando público…", ir: () => undefined }
        : null;

  const erro = (passo: number) =>
    ed.erro && ed.passo === passo ? (
      <p role="alert" className="mk-cel-aviso mk-cel-aviso-perigo">
        {ed.erro}
      </p>
    ) : null;

  const alternarPrevia = (
    <Pilulas
      rotulo="Formato da prévia"
      valor={ed.previewMovel ? "celular" : "computador"}
      aoEscolher={(v) => ed.setPreviewMovel(v === "celular")}
      opcoes={[
        { valor: "computador", rotulo: "Computador" },
        { valor: "celular", rotulo: "Celular" },
      ]}
    />
  );

  const passos: Passo[] = [
    {
      id: "publico",
      titulo: ETAPAS_CAMPANHA[0],
      falta: faltaPublico,
      rotulo: "Continuar para conteúdo",
      aoContinuar: () => ed.executar({ ir: 1 }),
      conteudo: (
        <div className="mk-editor mk-cel-form">
          {erro(0)}
          <section className="cel-cartao mk-cel-cartao">
            <h2>Identificação</h2>
            <Field label="Nome da promoção" req>
              <Input ref={nomeRef} maxLength={100} value={ed.dados.nome} onChange={(e) => ed.aplicar({ nome: e.target.value })} />
            </Field>
            <Field label="Loja">
              <Select
                value={ed.dados.loja_id ?? ""}
                placeholder="Loja ativa"
                options={ed.lojas.data?.map((l) => ({ value: l.id, label: l.nome })) ?? []}
                onChange={(e) => ed.aplicar({ loja_id: e.target.value || undefined })}
              />
              <ErroOpcoes q={ed.lojas} oque={OQUE.lojas} />
            </Field>
          </section>
          <div ref={publicoRef}>
            <PublicoCelular chave={`mk-publico-editor:${abertura}:${ed.visitaPublico}`} inicial={ed.dados} atualizar={ed.atualizarPublico} />
          </div>
        </div>
      ),
    },
    {
      id: "conteudo",
      titulo: ETAPAS_CAMPANHA[1],
      rotulo: "Continuar para envio",
      aoContinuar: () => ed.executar({ ir: 2 }),
      conteudo: (
        <div className="mk-editor mk-cel-form">
          {erro(1)}
          <section className="cel-cartao mk-cel-cartao">
            <h2>Cabeçalho do e-mail</h2>
            <Field label="Assunto">
              <Input maxLength={200} value={ed.dados.assunto ?? ""} onChange={(e) => ed.aplicar({ assunto: e.target.value })} />
            </Field>
            <Field label="Texto de prévia">
              <Input maxLength={250} value={ed.dados.pre_cabecalho ?? ""} onChange={(e) => ed.aplicar({ pre_cabecalho: e.target.value })} />
            </Field>
            <Field label="Nome do remetente">
              <Input maxLength={100} value={ed.dados.remetente_nome ?? ""} onChange={(e) => ed.aplicar({ remetente_nome: e.target.value })} />
            </Field>
            <Field label="Responder para">
              <Input kind="email" type="email" value={ed.dados.responder_para ?? ""} onChange={(e) => ed.aplicar({ responder_para: e.target.value })} />
            </Field>
          </section>

          <section className="cel-cartao mk-cel-cartao" aria-label="Adicionar bloco">
            <h2>Adicionar bloco</h2>
            <div className="mk-cel-botoes">
              {TIPOS_BLOCO.map(({ value, label }) => (
                <Button type="button" key={value} className="btn" disabled={ed.blocos.length >= 40} onClick={() => ed.adicionarBloco(value)}>
                  Adicionar {label.toLowerCase()}
                </Button>
              ))}
            </div>
          </section>

          {bloco && (
            <section className="cel-cartao mk-cel-cartao">
              <h2>{TIPOS_BLOCO.find((t) => t.value === bloco.tipo)?.label}</h2>
              <div className="mk-cel-form">
                <EditarBlocoCampanha key={ed.selecionado} bloco={bloco} mudar={(b) => ed.alterarBloco(ed.selecionado, b)} />
              </div>
              <div className="mk-cel-botoes">
                <Button type="button" className="btn" disabled={ed.selecionado === 0} onClick={() => ed.moverBloco(ed.selecionado, ed.selecionado - 1)}>
                  Subir
                </Button>
                <Button type="button" className="btn" disabled={ed.selecionado === ed.blocos.length - 1} onClick={() => ed.moverBloco(ed.selecionado, ed.selecionado + 1)}>
                  Descer
                </Button>
                <Button type="button" className="btn" onClick={() => ed.removerBloco(ed.selecionado)}>
                  <Trash className="ic" aria-hidden="true" />
                  Remover bloco
                </Button>
              </div>
            </section>
          )}

          <section className="cel-cartao mk-cel-cartao">
            <h2>Prévia da mensagem</h2>
            {alternarPrevia}
            <PreviaCampanha dados={ed.dados} movel={ed.previewMovel} selecionado={ed.selecionado} selecionar={ed.setSelecionado} />
          </section>
        </div>
      ),
    },
    {
      id: "envio",
      titulo: ETAPAS_CAMPANHA[2],
      falta: faltaEnvio,
      rotulo: "Revisar promoção",
      conteudo: (
        <div className="mk-editor mk-cel-form">
          {erro(2)}
          <section className="cel-cartao mk-cel-cartao">
            <h2>Data de envio</h2>
            <Field label="Envio">
              <Select
                aria-label="Envio"
                value={ed.modo}
                onChange={(e) => ed.setModo(e.target.value as "agora" | "agendar")}
                options={[
                  { value: "agora", label: "Enviar agora" },
                  { value: "agendar", label: "Agendar" },
                ]}
              />
            </Field>
            {ed.modo === "agendar" && (
              <Field label="Data e hora (Bahia)" req>
                <Input ref={quandoRef} aria-label="Data e hora (Bahia)" type="datetime-local" value={ed.quando} onChange={(e) => ed.setQuando(e.target.value)} />
              </Field>
            )}
            {podeEnviar && (
              <label className="mk-cel-check">
                <input type="checkbox" checked={ed.prioritaria} onChange={(e) => ed.setPrioritaria(e.target.checked)} />
                Priorizar sobre as agendadas desta empresa
              </label>
            )}
            <p className="mk-cel-texto">Os envios são realizados entre 08:00 e 20:00, no horário da Bahia.</p>
          </section>

          <section className="cel-cartao mk-cel-cartao">
            <h2>Previsão de envio</h2>
            {estadoDaLista(ed.previsao, false) === "erro" && <ErroCarregar q={ed.previsao} oque="a previsão de envio" />}
            <AvisoAtualizar q={ed.previsao} />
            {!!ed.previsao.data?.length && (
              <dl className="mk-cel-dl">
                {ed.previsao.data.map((d) => (
                  <div key={d.dia}>
                    <dt>{dataCurta(d.dia)}</dt>
                    <dd>
                      {d.envios} seus · {d.outras_campanhas} de outras
                    </dd>
                  </div>
                ))}
              </dl>
            )}
          </section>
        </div>
      ),
    },
    {
      id: "revisao",
      titulo: ETAPAS_CAMPANHA[3],
      falta: faltaRevisao,
      secundaria: podeEnviar ? { rotulo: "Enviar teste", aoTocar: () => setTesteAberto(true), testid: "mk-abrir-teste" } : undefined,
      conteudo: (
        <div className="mk-editor mk-cel-form">
          {erro(3)}
            {/* Desenho campanha.webp: cartão com linhas de Público e Canal/Remetente + «Alterar» */}
            <ul className="cel-cartao cel-lista" aria-label="Resumo da campanha">
              <Linha
                inicio={
                  <span className="mk-cel-resumo-icone" aria-hidden="true">
                    <Users className="ic" />
                  </span>
                }
                titulo={descreverPublico(ed.dados.condicoes ?? [], ed.dados.combinar ?? "e")}
                secundaria={
                  contagem
                    ? `${contagem.fora_do_bloqueio} ${contagem.fora_do_bloqueio === 1 ? "destinatário autorizado" : "destinatários autorizados"}`
                    : ed.contagemRevisao.isError
                      ? "Não foi possível calcular o público"
                      : "Calculando destinatários…"
                }
                situacao={{ texto: "Alterar", tom: "info" }}
                aoTocar={() => irPara(0)}
                testid="mk-rev-publico"
              />
              <Linha
                inicio={
                  <span className="mk-cel-resumo-icone" aria-hidden="true">
                    <EnvelopeSimple className="ic" />
                  </span>
                }
                titulo="E-mail"
                secundaria={`${ed.dados.remetente_nome?.trim() || "Remetente padrão"} · ${lojaSelecionada}`}
                situacao={{ texto: "Alterar", tom: "info" }}
                aoTocar={() => irPara(1)}
                testid="mk-rev-canal"
              />
            </ul>

            {/* Detalhamento obrigatório de público, contagem e exclusões antes de enviar */}
            <section className="cel-cartao mk-cel-cartao" data-testid="mk-rev-exclusoes">
              <h2>Público e exclusões</h2>
              {ed.semRedeContagem ? (
                <>
                  <SemConexao detalhe="Conecte-se à internet para conferir o público e as exclusões antes de enviar." />
                  <Button type="button" className="cel-bt" onClick={() => void ed.contagemRevisao.refetch()}>
                    Tentar novamente
                  </Button>
                </>
              ) : estadoDaLista(ed.contagemRevisao, false) === "erro" ? (
                <ErroCarregar q={ed.contagemRevisao} oque="a contagem de destinatários" />
              ) : !contagem ? (
                <p className="mk-cel-texto">Calculando destinatários e exclusões…</p>
              ) : (
                <>
                  <dl className="mk-cel-dl">
                    <div>
                      <dt>Atendem às condições</dt>
                      <dd>{contagem.atendem}</dd>
                    </div>
                    <div>
                      <dt>Com e-mail válido</dt>
                      <dd>{contagem.com_email}</dd>
                    </div>
                    <div>
                      <dt>Com consentimento ativo</dt>
                      <dd>{contagem.com_consentimento}</dd>
                    </div>
                    <div>
                      <dt>Destinatários que receberão</dt>
                      <dd data-testid="mk-rev-total">{contagem.fora_do_bloqueio}</dd>
                    </div>
                  </dl>
                  <p className="mk-cel-aviso">Exclusões: {resumoExclusoesPublico(contagem)}</p>
                </>
              )}
            </section>

            {/* Desenho campanha.webp: seção Mensagem com link Editar e prévia */}
            <Secao titulo="Mensagem" acao={{ rotulo: "Editar", aoTocar: () => irPara(1) }}>
              <div className="cel-cartao mk-cel-cartao">
                {alternarPrevia}
                <PreviaCampanha dados={ed.dados} movel={ed.previewMovel} />
                <ul className="mk-cel-lista-simples">
                  <li>{ed.dados.assunto?.trim() ? "Assunto preenchido" : "Assunto pendente"}</li>
                  <li>{ed.dados.pre_cabecalho?.trim() ? "Texto de prévia preenchido" : "Texto de prévia em branco"}</li>
                  <li>
                    {ed.blocos.length} {ed.blocos.length === 1 ? "bloco de conteúdo" : "blocos de conteúdo"}
                  </li>
                  <li>Descadastro no rodapé</li>
                </ul>
              </div>
            </Secao>

            <Secao titulo="Programação de envio" acao={{ rotulo: "Alterar", aoTocar: () => irPara(2) }}>
              <div className="cel-cartao mk-cel-cartao">
                <dl className="mk-cel-dl">
                  <div>
                    <dt>Quando</dt>
                    <dd>
                      {ed.modo === "agendar" && ed.quando
                        ? `Agendada para ${fmtDataHoraSeg(deInputDataHora(ed.quando), FUSO_BRASILIA)}`
                        : "Enviar na próxima janela disponível"}
                    </dd>
                  </div>
                  {ed.prioritaria && (
                    <div>
                      <dt>Prioridade</dt>
                      <dd>Prioritária sobre as agendadas</dd>
                    </div>
                  )}
                </dl>
              </div>
            </Secao>
        </div>
      ),
    },
  ];

  return (
    <div className="mk-cel">
      <Passos
        nome={`mk-campanha-editor:${abertura}`}
        titulo={ed.dados.nome || "Nova promoção"}
        passos={passos}
        atual={ed.passo}
        aoMudar={irPara}
        aoVoltar={saida.pedir}
        aoConcluir={podeEnviar ? ed.enviarComConfirmacao : salvarRascunho}
        rotuloConcluir={!podeEnviar ? "Salvar rascunho" : ed.modo === "agendar" ? "Agendar promoção" : "Confirmar envio"}
        testidConcluir="mk-enviar-promocao"
        salvando={ed.ocupado}
        rotuloSalvando={ed.passo === 3 && podeEnviar ? (ed.modo === "agendar" ? "Agendando…" : "Enviando…") : "Salvando…"}
        acoes={[{ rotulo: "Salvar rascunho", icone: FloppyDisk, aoTocar: () => void salvarRascunho(), testid: "mk-salvar-rascunho" }]}
        saida={{
          node: (
            <>
              <span ref={saida.ref} hidden />
              {saida.node}
            </>
          ),
        }}
      />

      <Folha
        aberta={testeAberto}
        titulo="Enviar e-mail de teste"
        onFechar={() => {
          ed.abortar();
          ed.setEmails("");
          setTesteAberto(false);
        }}
        testid="mk-folha-teste"
        rodape={
          <Button
            type="button"
            className="cel-bt primary alto mk-cel-rodape-cheio"
            disabled={!ed.emails.trim() || ed.ocupado}
            carregando={ed.ocupado}
            onClick={() =>
              void ed.testarComConfirmacao(() => {
                ed.setEmails("");
                setTesteAberto(false);
              })
            }
          >
            Enviar teste
          </Button>
        }
      >
        <div className="mk-cel-form">
          {ed.erro && (
            <p role="alert" className="mk-cel-aviso mk-cel-aviso-perigo">
              {ed.erro}
            </p>
          )}
          <Field label="Endereços de teste" hint="Até 5 e-mails separados por vírgula">
            <Input
              kind="email"
              type="text"
              value={ed.emails}
              placeholder="nome@empresa.com.br"
              onChange={(e) => ed.setEmails(e.target.value)}
            />
          </Field>
        </div>
      </Folha>

      {ed.confirmNode}
    </div>
  );
}
