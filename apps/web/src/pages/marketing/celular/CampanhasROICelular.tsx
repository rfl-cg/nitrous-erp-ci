// Campanhas (ROI) no celular (CEL-16B): lista com busca por voz e editor com dados da campanha e custos empilhados.
import { Megaphone, Plus, Trash } from "@phosphor-icons/react";
import { useRef } from "react";
import { brl } from "../../../lib/format";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { EsqueletoLista, SemConexao } from "../../../ui/celular/Estados";
import { Linha } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular } from "../../../ui/celular/ListaCelular";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { useLayer } from "../../../ui/layers";
import { Microfone } from "../../../ui/Microfone";
import { BotoesPagina } from "../../../ui/Paginacao";
import { Button, Empty, Field, Input, Textarea } from "../../../ui/ui";
import { BuscaSelect } from "../../itens/comum";
import {
  buscarContasPagarVinculo,
  buscarPromocoesVinculo,
  campanhaROIVazia,
  corpoCampanhaROI,
  TAMANHO_CAMPANHAS_ROI,
  useCampanhaROIEditor,
  useCampanhasROI,
  type CampanhaROIInput,
} from "../campanhas-roi-regras";
import "./marketing-celular.css";

/** Camada do editor montada antes de qualquer folha (defeito n). */
function CamadaDoEditor({ aoVoltar }: { aoVoltar: () => void }) {
  const ref = useRef<HTMLSpanElement>(null);
  useLayer(true, ref, aoVoltar, false, true);
  return <span ref={ref} hidden />;
}

export default function CampanhasROICelular() {
  const st = useCampanhasROI();

  if (!st.podeVer) {
    return (
      <div className="mk-cel">
        <Tela nome="mk-campanhas-roi" topo={<Topo titulo="Campanhas" />}>
          <section className="cel-cartao mk-cel-cartao">
            <p className="mk-cel-texto">Você não tem permissão para acessar campanhas.</p>
          </section>
        </Tela>
      </div>
    );
  }

  if (st.edicao !== undefined) {
    if (st.edicao && st.semRedeDetalhe) {
      return (
        <div className="mk-cel">
          <CamadaDoEditor aoVoltar={st.fecharEdicao} />
          <Tela nome={`mk-campanha-roi:${st.edicao}`} topo={<Topo titulo="Campanha" aoVoltar={st.fecharEdicao} />}>
            <section className="cel-cartao mk-cel-cartao">
              <SemConexao detalhe="Conecte-se à internet para abrir os dados da campanha." />
              <Button type="button" className="cel-bt" onClick={() => void st.detalhe.refetch()}>
                Tentar novamente
              </Button>
            </section>
          </Tela>
        </div>
      );
    }
    if (st.edicao && st.detalhe.isPending) {
      return (
        <div className="mk-cel">
          <CamadaDoEditor aoVoltar={st.fecharEdicao} />
          <Tela nome={`mk-campanha-roi:${st.edicao}`} topo={<Topo titulo="Campanha" aoVoltar={st.fecharEdicao} />}>
            <EsqueletoLista linhas={3} />
          </Tela>
        </div>
      );
    }
    if (st.edicao && estadoDaLista(st.detalhe, false) === "erro") {
      return (
        <div className="mk-cel">
          <CamadaDoEditor aoVoltar={st.fecharEdicao} />
          <Tela nome={`mk-campanha-roi:${st.edicao}`} topo={<Topo titulo="Campanha" aoVoltar={st.fecharEdicao} />}>
            <ErroCarregar q={st.detalhe} oque="a campanha" />
          </Tela>
        </div>
      );
    }
    return (
      <EditorCampanhaCelular
        key={`${st.edicao}-${st.abertura}`}
        id={st.edicao}
        abertura={st.abertura}
        inicial={st.detalhe.data ? corpoCampanhaROI(st.detalhe.data) : campanhaROIVazia()}
        editavel={st.podeEditar}
        aoFechar={st.fecharEdicao}
      />
    );
  }

  const itens = st.lista.data?.items ?? [];
  const total = st.lista.data?.total ?? 0;

  return (
    <div className="mk-cel">
      <Tela
        nome="mk-campanhas-roi"
        topo={
          <Topo
            titulo="Campanhas"
            acoes={st.podeEditar ? [{ rotulo: "Nova campanha", icone: Plus, aoTocar: () => st.abrirEdicao(""), testid: "nova-campanha-roi" }] : undefined}
          />
        }
      >
        <BuscaCelular
          rotulo="Buscar campanhas"
          valor={st.busca}
          aoMudar={st.buscar}
          ditado={<Microfone aoTexto={st.buscar} />}
        />

        {st.semRedeLista ? (
          <section className="cel-cartao mk-cel-cartao">
            <SemConexao detalhe="Conecte-se à internet para consultar as campanhas." />
            <Button type="button" className="cel-bt" onClick={() => void st.lista.refetch()}>
              Tentar novamente
            </Button>
          </section>
        ) : (
          <ListaCelular
            consulta={st.lista}
            oque="as campanhas"
            rotulo="Campanhas"
            itens={itens}
            chave={(c) => c.id}
            vazio={
              <Empty
                icon={<Megaphone className="ic" />}
                title="Nenhuma campanha encontrada."
                text="Cadastre campanhas para acompanhar custos e retorno sobre investimento."
              />
            }
            linha={(c) => (
              <Linha
                titulo={c.nome}
                secundaria={c.canal}
                situacao={{ texto: c.ativo ? "Ativa" : "Inativa", tom: c.ativo ? "sucesso" : "neutro" }}
                seta
                aoTocar={() => st.abrirEdicao(c.id)}
                testid="linha-campanha-roi"
              />
            )}
          />
        )}

        {total > TAMANHO_CAMPANHAS_ROI && (
          <div className="mk-cel-paginacao">
            <BotoesPagina pagina={st.pagina} total={total} tamanho={TAMANHO_CAMPANHAS_ROI} paginar={st.paginar} />
          </div>
        )}
      </Tela>
    </div>
  );
}

function EditorCampanhaCelular({
  id,
  abertura,
  inicial,
  editavel,
  aoFechar,
}: {
  id: string;
  abertura: number;
  inicial: CampanhaROIInput;
  editavel: boolean;
  aoFechar: () => void;
}) {
  const ed = useCampanhaROIEditor({ id, abertura, inicial, editavel, celular: true, aoSalvar: () => { fechar.liberar(); aoFechar(); } });
  const fechar = useFecharComPergunta(ed.sujo && ed.podeAlterar, () => {
    ed.descartar();
    aoFechar();
  });
  const nomeRef = useRef<HTMLInputElement>(null);
  const canalRef = useRef<HTMLInputElement>(null);
  const formRef = useRef<HTMLFormElement>(null);

  const falta = !ed.podeAlterar
    ? null
    : !ed.campanha.nome.trim()
      ? { texto: "Informe o nome da campanha", ir: () => nomeRef.current?.focus() }
      : !ed.campanha.canal.trim()
        ? { texto: "Informe o canal", ir: () => canalRef.current?.focus() }
        : null;

  const enviar = async () => {
    if (formRef.current && !formRef.current.reportValidity()) return;
    await ed.salvar();
  };

  return (
    <div className="mk-cel">
      <CamadaDoEditor aoVoltar={fechar.pedir} />
      <Tela
        nome={`mk-campanha-roi:${id || "nova"}`}
        topo={<Topo titulo={id ? "Campanha" : "Nova campanha"} aoVoltar={fechar.pedir} />}
        rodape={
          ed.podeAlterar ? (
            <RodapeTarefa
              acao={{
                id: "salvar-campanha-roi",
                rotulo: "Salvar campanha",
                aoTocar: enviar,
                carregando: ed.salvando,
                rotuloCarregando: "Salvando…",
                falta,
                testid: "salvar-campanha-roi",
              }}
            />
          ) : undefined
        }
      >
        <span ref={fechar.ref} hidden />
        <form
          ref={formRef}
          className="mk-cel-form"
          onSubmit={(e) => {
            e.preventDefault();
            void enviar();
          }}
        >
          <Secao titulo="Dados da campanha">
            <fieldset className="cel-cartao mk-cel-cartao" disabled={!ed.podeAlterar || ed.salvando}>
              <Field label="Nome" req error={ed.erros.nome}>
                <Input ref={nomeRef} required maxLength={100} value={ed.campanha.nome} onChange={(e) => ed.mudar("nome", e.target.value)} />
              </Field>
              <Field label="Canal" req error={ed.erros.canal}>
                <Input ref={canalRef} required maxLength={80} placeholder="Ex.: Instagram" value={ed.campanha.canal} onChange={(e) => ed.mudar("canal", e.target.value)} />
              </Field>
              <div className="mk-cel-par">
                <Field label="Início" req error={ed.erros.inicio}>
                  <Input required type="date" value={ed.campanha.inicio} onChange={(e) => ed.mudar("inicio", e.target.value)} />
                </Field>
                <Field label="Fim" req error={ed.erros.fim}>
                  <Input required type="date" min={ed.campanha.inicio} value={ed.campanha.fim} onChange={(e) => ed.mudar("fim", e.target.value)} />
                </Field>
              </div>
              <label className="mk-cel-check">
                <input type="checkbox" checked={ed.campanha.ativo} onChange={(e) => ed.mudar("ativo", e.target.checked)} />
                Ativa
              </label>
              <Field label="Observações" error={ed.erros.observacoes}>
                <Textarea rows={3} maxLength={4000} value={ed.campanha.observacoes ?? ""} onChange={(e) => ed.mudar("observacoes", e.target.value)} />
              </Field>
              {ed.campanha.email_campanha_id ? (
                <div className="mk-cel-vinculo">
                  <span>Promoção por e-mail vinculada</span>
                  {ed.podeAlterar && ed.can("marketing.promocoes.ver|marketing.promocoes.editar") && (
                    <Button type="button" className="btn" onClick={() => ed.mudar("email_campanha_id", undefined)}>
                      Desvincular promoção
                    </Button>
                  )}
                </div>
              ) : (
                ed.podeAlterar &&
                ed.can("marketing.promocoes.ver|marketing.promocoes.editar") && (
                  <BuscaSelect
                    label="Buscar promoção por e-mail"
                    placeholder="Buscar pelo nome"
                    buscar={buscarPromocoesVinculo}
                    render={(c) => c.nome}
                    onPick={(c) => ed.mudar("email_campanha_id", c.id)}
                  />
                )
              )}
              {ed.erros.email_campanha_id && <p role="alert" className="mk-cel-alerta-texto">{ed.erros.email_campanha_id}</p>}
            </fieldset>
          </Secao>

          <Secao titulo="Custos">
            <fieldset className="cel-cartao mk-cel-cartao" disabled={!ed.podeAlterar || ed.salvando}>
              {ed.temInacessivel && <p className="mk-cel-aviso">Esta campanha tem custos vinculados a uma loja fora do seu acesso.</p>}
              {ed.erros.custos && <p role="alert" className="mk-cel-alerta-texto">{ed.erros.custos}</p>}
              {ed.campanha.custos.map((c, i) => (
                <div className="mk-cel-subcartao" key={ed.chaves[i]}>
                  <div className="mk-cel-subcartao-topo">
                    <strong>Custo {i + 1}</strong>
                    {ed.podeAlterar && ed.campanha.custos.length > 1 && (
                      <Button type="button" className="btn" aria-label={`Remover custo ${i + 1}`} onClick={() => ed.removerCusto(i)}>
                        <Trash className="ic" aria-hidden="true" />
                        Remover
                      </Button>
                    )}
                  </div>
                  <div className="mk-cel-par">
                    <Field label="Data do custo" req>
                      <Input type="date" required value={c.data} onChange={(e) => ed.mudarCusto(i, { data: e.target.value })} />
                    </Field>
                    <Field label="Valor do custo" req={!c.lancamento_id}>
                      <Input
                        required={!c.lancamento_id}
                        readOnly={!!c.lancamento_id}
                        inputMode="decimal"
                        value={c.valor}
                        onChange={(e) => ed.mudarCusto(i, { valor: e.target.value })}
                      />
                    </Field>
                  </div>
                  <Field label="Descrição do custo" req>
                    <Input required maxLength={200} value={c.descricao} onChange={(e) => ed.mudarCusto(i, { descricao: e.target.value })} />
                  </Field>
                  {c.lancamento_id ? (
                    <div className="mk-cel-vinculo">
                      <span>Lançamento vinculado</span>
                      {ed.podeAlterar && ed.can("financeiro.pagar.ver") && (
                        <Button type="button" className="btn" onClick={() => ed.mudarCusto(i, { lancamento_id: undefined, valor: "" })}>
                          Desvincular lançamento
                        </Button>
                      )}
                    </div>
                  ) : (
                    ed.podeAlterar &&
                    ed.can("financeiro.pagar.ver") && (
                      <BuscaSelect
                        label="Buscar conta a pagar"
                        placeholder="Buscar lançamento"
                        buscar={buscarContasPagarVinculo}
                        render={(l) => `${l.descricao} · ${brl(Number(l.valor))}`}
                        onPick={(l) => ed.mudarCusto(i, { lancamento_id: l.id, descricao: l.descricao, valor: l.valor })}
                      />
                    )
                  )}
                </div>
              ))}
              {ed.podeAlterar && (
                <Button type="button" className="cel-bt" disabled={ed.campanha.custos.length >= 200} onClick={ed.adicionarCusto}>
                  <Plus className="ic" aria-hidden="true" />
                  Adicionar custo
                </Button>
              )}
            </fieldset>
          </Secao>

          {ed.erroGeral && <p role="alert" className="mk-cel-aviso mk-cel-aviso-perigo">{ed.erroGeral}</p>}
        </form>
        {fechar.node}
      </Tela>
    </div>
  );
}
