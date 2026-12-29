// Contas fixas no celular (CEL-13B): lista com busca, pílulas de situação, detalhe em folha (molde `conta`)
// e criação/edição em folha, reaproveitando `fixas-regras.ts` e `RateioModal`.
import { DotsThreeVertical, Pause, PencilSimple, Play, Plus, Repeat, SlidersHorizontal, Sparkle, Trash } from "@phosphor-icons/react";
import { useMemo, useState } from "react";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { alternarNaLista } from "../../../lib/alternar-na-lista";
import { brl, plural } from "../../../lib/format";
import { parseNum } from "../../../lib/numeros";
import { ehListaTexto, usePrefLocal } from "../../../lib/prefs-local";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha, FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular, TotalDaLista } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, type AcaoTopo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { SelectBusca } from "../../../ui/SelectBusca";
import { Button, Empty, Field, Input, Select } from "../../../ui/ui";
import { AdicionarIAModal, useRascunhoIA } from "../AdicionarIA";
import { contasDoPlano, dataBRd, EntidadeEscolhida, ENTIDADES, OQUE, type EntidadeTipo } from "../comum";
import {
  COLUNAS_FIXAS,
  fixaDeRascunho,
  fixaNova,
  SITUACAO_FIXA,
  UNIDADES_FIXA,
  useContasFixas,
  useFixaForm,
  valorLiquidoFixa,
  type EstadoFixa,
  type Fixa,
} from "../fixas-regras";
import { RateioModal, ResumoRateio } from "../Rateio";
import "./fin-extras-celular.css";

const INFORMACOES = [
  { valor: "plano", rotulo: "Plano de contas" },
  { valor: "forma", rotulo: "Pagamento" },
  { valor: "conta", rotulo: "Conta bancária" },
  { valor: "gera", rotulo: "Antecedência" },
  { valor: "loja", rotulo: "Loja" },
];

export default function FixasCelular() {
  const st = useContasFixas(true);
  // erro-silencioso: sem status da IA o atalho não aparece e a tela segue igual
  const statusIA = useRascunhoIA();
  const padraoColunas = useMemo(() => COLUNAS_FIXAS.filter((c) => !c.papel && !c.desligada).map((c) => c.id), []);
  const [colunasMarcadas, setColunasMarcadas] = usePrefLocal<string[]>("fin-fixas-colunas", padraoColunas, ehListaTexto);
  const verColuna = (id: string) => colunasMarcadas.includes(id);

  const [detalhe, setDetalhe] = useEstadoDaTela<Fixa | null>("fin-fixas:detalhe", null);
  const [folha, setFolha] = useState<"" | "mais" | "informacoes" | "ia">("");
  const fecharFolha = () => setFolha("");

  const podeCriar = st.can("financeiro.pagar.criar");
  const podeEditar = st.can("financeiro.pagar.editar");
  const podeExcluir = st.can("financeiro.pagar.excluir");
  const podeIA = podeCriar && st.can("ia.usar") && !!statusIA.data?.disponivel;
  const semRede = !st.lista.data && st.lista.isPaused && !st.lista.isError;

  const acoesMais: AcaoDaFolha[] = [
    ...(podeCriar ? [{ rotulo: "Nova conta fixa", icone: Plus, aoTocar: () => st.setEdit(fixaNova()) }] : []),
    ...(podeIA ? [{ rotulo: "Adicionar com IA", icone: Sparkle, aoTocar: () => setFolha("ia") }] : []),
    { rotulo: "Informações da lista", icone: SlidersHorizontal, aoTocar: () => setFolha("informacoes") },
  ];

  const acoesTopo: readonly [AcaoTopo?, AcaoTopo?] = [
    podeCriar ? { rotulo: "Nova conta fixa", icone: Plus, aoTocar: () => st.setEdit(fixaNova()), testid: "nova-fixa" } : undefined,
    { rotulo: "Mais ações", icone: DotsThreeVertical, abre: "dialog", aoTocar: () => setFolha("mais") },
  ];

  const pilulas = [
    { valor: "", rotulo: "Todas" },
    { valor: "ativa", rotulo: "Ativas" },
    { valor: "pausada", rotulo: "Pausadas" },
    { valor: "encerrada", rotulo: "Encerradas" },
  ];

  const detalheAtual = detalhe ? st.itens.find((x) => x.id === detalhe.id) ?? detalhe : null;

  return (
    <div className="finx-cel">
      <Tela nome="fin-fixas" topo={<Topo titulo="Contas fixas" acoes={acoesTopo} />}>
        <BuscaCelular rotulo="Buscar conta fixa" valor={st.q} aoMudar={st.setQ} testid="busca-fixa" />

        <Pilulas rotulo="Situação" opcoes={pilulas} valor={st.sit} aoEscolher={st.setSit} />

        {podeCriar && st.can("ia.usar") && statusIA.data && !statusIA.data.disponivel && (
          <div className="finx-cel-ia-dica" data-testid="adicionar-ia-dica" title={statusIA.data.dica}>
            <Sparkle className="ic" aria-hidden="true" />
            <span>IA desativada</span>
          </div>
        )}

        {!st.lista.isError && st.lista.data && (
          <TotalDaLista
            rotulo={st.sit || st.q ? "Contas encontradas" : "Contas fixas"}
            valor={`${st.lista.data.total} ${plural(st.lista.data.total, "conta", "contas")}`}
          />
        )}

        {semRede ? (
          <div className="cel-cartao finx-cel-cartao">
            <SemConexao detalhe="Conecte-se à internet para consultar e gerenciar as contas fixas." />
            <Button type="button" className="cel-bt" onClick={() => void st.lista.refetch()}>
              Tentar novamente
            </Button>
          </div>
        ) : (
          <ListaCelular
            consulta={st.lista}
            oque="as contas fixas"
            rotulo="Contas fixas"
            itens={st.itens}
            chave={(f) => f.id}
            paginacao={st.lista}
            vazio={
              <Empty
                icon={<Repeat className="ic" />}
                title={st.q || st.sit ? "Nenhuma conta fixa encontrada" : "Nenhuma conta fixa cadastrada"}
                text={
                  st.q || st.sit
                    ? "Altere a busca ou a situação para ver outras contas fixas."
                    : "Cadastre uma única vez as despesas recorrentes, como aluguel, condomínio e assinaturas."
                }
                action={
                  st.q || st.sit ? (
                    <button type="button" className="btn ghost" onClick={() => (st.setQ(""), st.setSit(""))}>
                      Limpar filtros
                    </button>
                  ) : (
                    podeCriar && (
                      <button type="button" className="btn primary" onClick={() => st.setEdit(fixaNova())}>
                        Nova conta fixa
                      </button>
                    )
                  )
                }
              />
            }
            linha={(f) => {
              const s = SITUACAO_FIXA[f.situacao] ?? { rotulo: f.situacao, tom: "neutro" as const };
              const un = UNIDADES_FIXA.find((u) => u.value === f.unidade)?.label ?? f.unidade;
              const extras: string[] = [];
              if (f.entidade_nome) extras.push(f.entidade_nome);
              extras.push(`a cada ${f.intervalo} ${un}`);
              if (f.situacao !== "encerrada" && f.proximo_vencimento) extras.push(`próximo ${dataBRd(f.proximo_vencimento)}`);
              if (verColuna("plano") && f.plano_conta_nome) extras.push(`${f.plano_conta_codigo} ${f.plano_conta_nome}`);
              if (verColuna("forma") && f.forma_nome) extras.push(f.forma_nome);
              if (verColuna("conta") && f.conta_bancaria_nome) extras.push(f.conta_bancaria_nome);
              if (verColuna("gera")) extras.push(`${f.gerar_dias_antes} ${plural(f.gerar_dias_antes, "dia", "dias")} antes`);
              if (verColuna("loja") && f.loja_nome) extras.push(f.loja_nome);
              return (
                <Linha
                  titulo={f.descricao}
                  secundaria={
                    <>
                      <span className="finx-cel-l">{extras.join(" · ")}</span>
                      <span className="finx-cel-l">
                        {f.gerados} {plural(f.gerados, "fatura gerada", "faturas geradas")}
                      </span>
                      {f.rateio.length > 0 && (
                        <span className="finx-cel-l" data-testid="fixa-rateada">
                          rateada em {f.rateio.length} {plural(f.rateio.length, "linha", "linhas")}
                        </span>
                      )}
                    </>
                  }
                  valor={brl(valorLiquidoFixa(f))}
                  situacao={{ texto: s.rotulo, tom: s.tom }}
                  seta
                  abreDialogo
                  aoTocar={() => setDetalhe(f)}
                  testid="linha-fixa"
                />
              );
            }}
          />
        )}
      </Tela>

      <FolhaDeAcoes aberta={folha === "mais"} onFechar={fecharFolha} acoes={acoesMais} />

      <Folha aberta={folha === "informacoes"} titulo="Informações da lista" onFechar={fecharFolha}>
        <div className="finx-cel-form">
          {INFORMACOES.map((it) => (
            <label key={it.valor} className="finx-cel-marca">
              <input
                type="checkbox"
                checked={colunasMarcadas.includes(it.valor)}
                onChange={(e) => setColunasMarcadas(alternarNaLista(colunasMarcadas, it.valor, e.target.checked))}
              />
              <span>{it.rotulo}</span>
            </label>
          ))}
        </div>
      </Folha>

      {folha === "ia" && (
        <AdicionarIAModal
          tipo="fixa"
          onClose={fecharFolha}
          onPronto={(r) => {
            fecharFolha();
            st.setEdit(fixaDeRascunho(r));
          }}
        />
      )}

      {detalheAtual && (
        <Folha
          aberta
          titulo={detalheAtual.descricao}
          onFechar={() => {
            st.descartarGerarAgora();
            setDetalhe(null);
          }}
          rodape={
            <div className="finx-cel-acoes-col">
              {detalheAtual.situacao === "ativa" && podeCriar && (
                <Button
                  type="button"
                  className="cel-bt primary alto finx-cel-rodape-cheio"
                  disabled={st.agindo}
                  carregando={st.agindo}
                  onClick={() => void st.acao(detalheAtual, "gerar-agora", () => setDetalhe(null))}
                  data-testid="fixa-gerar-agora"
                >
                  <Plus className="ic" aria-hidden="true" />
                  Gerar a próxima fatura agora
                </Button>
              )}
              {detalheAtual.situacao === "pausada" && podeEditar && (
                <Button
                  type="button"
                  className="cel-bt primary alto finx-cel-rodape-cheio"
                  disabled={st.agindo}
                  carregando={st.agindo}
                  onClick={() => void st.acao(detalheAtual, "reativar", () => setDetalhe(null))}
                >
                  <Play className="ic" aria-hidden="true" />
                  Reativar
                </Button>
              )}
              <div className="finx-cel-acoes-linha">
                {podeEditar && (
                  <Button
                    type="button"
                    className="cel-bt"
                    aria-label={`Editar ${detalheAtual.descricao}`}
                    onClick={() => {
                      const alvo = detalheAtual;
                      setDetalhe(null);
                      st.editar(alvo);
                    }}
                  >
                    <PencilSimple className="ic" aria-hidden="true" />
                    Editar
                  </Button>
                )}
                {detalheAtual.situacao === "ativa" && podeEditar && (
                  <Button
                    type="button"
                    className="cel-bt"
                    disabled={st.agindo}
                    carregando={st.agindo}
                    onClick={() => void st.acao(detalheAtual, "pausar", () => setDetalhe(null))}
                  >
                    <Pause className="ic" aria-hidden="true" />
                    Pausar
                  </Button>
                )}
                {podeExcluir && (
                  <Button
                    type="button"
                    className="cel-bt ghost"
                    disabled={st.excluindo}
                    carregando={st.excluindo}
                    style={{ color: "var(--danger)" }}
                    onClick={() => void st.excluir(detalheAtual, () => setDetalhe(null))}
                  >
                    <Trash className="ic" aria-hidden="true" />
                    Excluir
                  </Button>
                )}
              </div>
            </div>
          }
        >
          <div className="finx-cel-form">
            <div className="finx-cel-valor">{brl(valorLiquidoFixa(detalheAtual))}</div>
            <dl className="finx-cel-dl">
              <div>
                <dt>Situação</dt>
                <dd>{SITUACAO_FIXA[detalheAtual.situacao]?.rotulo ?? detalheAtual.situacao}</dd>
              </div>
              {detalheAtual.entidade_nome && (
                <div>
                  <dt>Fornecedor</dt>
                  <dd>{detalheAtual.entidade_nome}</dd>
                </div>
              )}
              <div>
                <dt>Repete</dt>
                <dd>
                  a cada {detalheAtual.intervalo} {UNIDADES_FIXA.find((u) => u.value === detalheAtual.unidade)?.label} (
                  {detalheAtual.repeticao === "sempre"
                    ? "para sempre"
                    : detalheAtual.repeticao === "vezes"
                      ? `${detalheAtual.repeticao_vezes} vezes`
                      : `até ${dataBRd(detalheAtual.repeticao_ate)}`}
                  )
                </dd>
              </div>
              <div>
                <dt>Próximo vencimento</dt>
                <dd>{detalheAtual.situacao === "encerrada" ? "—" : dataBRd(detalheAtual.proximo_vencimento)}</dd>
              </div>
              <div>
                <dt>Antecedência</dt>
                <dd>
                  {detalheAtual.gerar_dias_antes} {plural(detalheAtual.gerar_dias_antes, "dia", "dias")} antes
                </dd>
              </div>
              <div>
                <dt>Faturas geradas</dt>
                <dd>{detalheAtual.gerados}</dd>
              </div>
              <div>
                <dt>Plano de contas</dt>
                <dd>{detalheAtual.rateio.length > 0 ? `Rateada em ${detalheAtual.rateio.length} ${plural(detalheAtual.rateio.length, "linha", "linhas")}` : `${detalheAtual.plano_conta_codigo} ${detalheAtual.plano_conta_nome}`}</dd>
              </div>
              {detalheAtual.forma_nome && (
                <div>
                  <dt>Pagamento</dt>
                  <dd>{detalheAtual.forma_nome}</dd>
                </div>
              )}
              {detalheAtual.conta_bancaria_nome && (
                <div>
                  <dt>Conta bancária</dt>
                  <dd>{detalheAtual.conta_bancaria_nome}</dd>
                </div>
              )}
              {parseNum(detalheAtual.desconto) > 0 && (
                <div>
                  <dt>Desconto</dt>
                  <dd>{brl(detalheAtual.desconto)}</dd>
                </div>
              )}
              {parseNum(detalheAtual.juros) > 0 && (
                <div>
                  <dt>Juros</dt>
                  <dd>{brl(detalheAtual.juros)}</dd>
                </div>
              )}
              {detalheAtual.loja_nome && (
                <div>
                  <dt>Loja</dt>
                  <dd>{detalheAtual.loja_nome}</dd>
                </div>
              )}
              {detalheAtual.observacao && (
                <div>
                  <dt>Observação</dt>
                  <dd>{detalheAtual.observacao}</dd>
                </div>
              )}
            </dl>
          </div>
        </Folha>
      )}

      {st.edit && (
        <FixaFolha
          inicial={st.edit}
          onClose={() => st.setEdit(null)}
          onSaved={() => {
            st.setEdit(null);
            st.recarregar();
          }}
        />
      )}
      {st.confirmNode}
    </div>
  );
}

function FixaFolha({ inicial, onClose, onSaved }: { inicial: EstadoFixa; onClose: () => void; onSaved: () => void }) {
  const form = useFixaForm(inicial, onSaved, onClose);
  const guarda = useFecharComPergunta(form.sujo, form.fechar);
  const { f, set, setF, erros, contasLoja, formasPagar } = form;
  return (
    <>
      <Folha
        aberta
        titulo={f.id ? "Editar conta fixa" : "Nova conta fixa"}
        onFechar={guarda.pedir}
        rodape={
          <div className="finx-cel-rodape-par">
            <Button type="button" className="cel-bt alto" onClick={guarda.pedir}>
              Cancelar
            </Button>
            <Button
              type="button"
              className="cel-bt primary alto"
              onClick={form.executar}
              disabled={form.ocupado}
              carregando={form.ocupado}
              aria-busy={form.ocupado}
              data-testid="salvar-fixa"
            >
              {f.id ? "Atualizar" : "Cadastrar"}
            </Button>
          </div>
        }
      >
        <span ref={guarda.ref} hidden />
        <div className="finx-cel-form">
          {erros._ && <div className="note warn">{erros._}</div>}
          <ErroApoio
            consultas={[
              [form.plano, OQUE.plano],
              [form.centros, OQUE.centros],
              [form.formas, OQUE.formas],
              [form.contas, OQUE.contas],
            ]}
          />
          <Field label="Descrição da conta fixa" req error={erros.descricao}>
            <Input value={f.descricao} onChange={(e) => set("descricao", e.target.value)} data-testid="fixa-descricao" />
          </Field>
          <Field label="Valor de cada fatura (R$)" req error={erros.valor}>
            <Input inputMode="decimal" value={f.valor} onChange={(e) => set("valor", e.target.value)} data-testid="fixa-valor" />
          </Field>
          <Field label="Tipo de cadastro">
            <Select value={f.entidadeTipo} onChange={(e) => setF({ ...f, entidadeTipo: e.target.value as EntidadeTipo, entidade: null })} options={ENTIDADES} />
          </Field>
          <Field como="grupo" label="Fornecedor" error={erros.pessoa_id}>
            <div className="finx-cel-entidade">
              <EntidadeEscolhida
                tipo={f.entidadeTipo}
                escolhida={f.entidade}
                onPick={(p) => set("entidade", p)}
                onLimpar={() => set("entidade", null)}
                rotulo="Alterar"
                espalhado
              />
            </div>
          </Field>
          {f.rateio.length === 0 && (
            <>
              <Field label="Plano de contas" req error={erros.plano_conta_id}>
                <SelectBusca
                  value={f.plano}
                  onChange={(e) => set("plano", e.target.value)}
                  placeholder="Selecione"
                  options={contasDoPlano(form.plano.data, "pagar").map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))}
                  data-testid="fixa-plano"
                />
              </Field>
              <Field label="Centro de custo">
                <Select
                  value={f.centro}
                  onChange={(e) => set("centro", e.target.value)}
                  placeholder="Nenhum"
                  options={(form.centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))}
                />
              </Field>
            </>
          )}
          <div>
            {f.rateio.length > 0 && <ResumoRateio linhas={f.rateio} valor={parseNum(f.valor)} erro={erros.rateio} rotulo="Rateio da conta fixa" />}
            <Button type="button" className="cel-bt" onClick={() => form.setRateioAberto(true)} data-testid="fixa-ratear">
              Ratear{f.rateio.length > 0 ? ` (${f.rateio.length})` : ""}
            </Button>
            {f.rateio.length > 0 && (
              <p className="finx-cel-mudo" style={{ marginTop: 4 }}>
                Aplica-se às faturas geradas a partir de agora; as existentes não são alteradas.
              </p>
            )}
          </div>
          <Field label="Data de competência" error={erros.competencia} hint="Da próxima fatura. Vazio = o vencimento de cada uma">
            <Input type="date" value={f.competencia} onChange={(e) => set("competencia", e.target.value)} data-testid="fixa-competencia" />
          </Field>
          <Field label="Forma de pagamento" req error={erros.forma_pagamento_id}>
            <Select value={f.forma || formasPagar[0]?.id || ""} onChange={(e) => set("forma", e.target.value)} options={formasPagar.map((x) => ({ value: x.id, label: x.nome }))} />
          </Field>
          <Field label="Conta bancária" req error={erros.conta_bancaria_id}>
            <Select value={f.conta || contasLoja[0]?.id || ""} onChange={(e) => set("conta", e.target.value)} options={contasLoja.map((c) => ({ value: c.id, label: c.nome }))} />
          </Field>
          <div className="finx-cel-par">
            <Field label="Ocorrência: a cada" req>
              <Input inputMode="numeric" value={f.intervalo} onChange={(e) => set("intervalo", e.target.value)} />
            </Field>
            <Field label="Unidade">
              <Select value={f.unidade} onChange={(e) => set("unidade", e.target.value)} options={UNIDADES_FIXA} />
            </Field>
          </div>
          <div className="finx-cel-par">
            <Field label={f.id ? "Próximo vencimento" : "Primeiro vencimento"} req error={erros.proximo_vencimento}>
              <Input type="date" value={f.proximo} onChange={(e) => set("proximo", e.target.value)} />
            </Field>
            <Field label="Gerar o pagamento (dias antes)" error={erros.gerar_dias_antes}>
              <Input inputMode="numeric" value={f.dias} onChange={(e) => set("dias", e.target.value)} />
            </Field>
          </div>
          <Field label="Número de repetições" req>
            <Select
              value={f.repeticao}
              onChange={(e) => set("repeticao", e.target.value)}
              options={[
                { value: "sempre", label: "Para sempre" },
                { value: "vezes", label: "Um número de vezes" },
                { value: "ate", label: "Até uma data" },
              ]}
            />
          </Field>
          {f.repeticao === "vezes" && (
            <Field label="Número de vezes" req error={erros.repeticao_vezes}>
              <Input inputMode="numeric" value={f.vezes} onChange={(e) => set("vezes", e.target.value)} />
            </Field>
          )}
          {f.repeticao === "ate" && (
            <Field label="Data de término" req error={erros.repeticao_ate}>
              <Input type="date" value={f.ate} onChange={(e) => set("ate", e.target.value)} />
            </Field>
          )}
          <div className="finx-cel-par">
            <Field label="Desconto (R$)">
              <Input inputMode="decimal" value={f.desconto} onChange={(e) => set("desconto", e.target.value)} placeholder="0,00" />
            </Field>
            <Field label="Juros (R$)">
              <Input inputMode="decimal" value={f.juros} onChange={(e) => set("juros", e.target.value)} placeholder="0,00" />
            </Field>
          </div>
          <Field label="Observação">
            <Input value={f.obs} onChange={(e) => set("obs", e.target.value)} />
          </Field>
          {!f.id && (
            <label className="finx-cel-marca">
              <input type="checkbox" checked={f.agora} onChange={(e) => set("agora", e.target.checked)} />
              <span>Gerar a primeira fatura agora (incluída em Contas a pagar ao salvar a conta fixa)</span>
            </label>
          )}
        </div>
      </Folha>
      {guarda.node}
      {form.rateioAberto && (
        <RateioModal
          tipo="pagar"
          titulo="Ratear a conta fixa"
          valor={parseNum(f.valor)}
          inicial={f.rateio.length ? f.rateio : [{ plano: f.plano, centro: f.centro, percentual: "100,00" }]}
          consulta={form.tabelas}
          onClose={() => form.setRateioAberto(false)}
          onSave={(r) => {
            set("rateio", r);
            form.setRateioAberto(false);
          }}
        />
      )}
    </>
  );
}
