// Formulário de NFS-e no celular (CEL-15B): `FormularioPartes` em 4 partes (Dados, Tomador, Serviço, Valores).
// Compartilha toda lógica e cálculo de servidor via `useNotaServicoForm` (`nfseRegras.ts`).
import { PencilSimple, Trash, Warning } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, digits, formatDoc, iniciais } from "../../../lib/format";
import { useIrParaErro } from "../../../lib/ir-para-erro";
import { buscarClientesCadastro } from "../../../lib/listas-apoio";
import { OQUE } from "../../../lib/nomes-apoio";
import { useSaidaSegura } from "../../../lib/saida-segura";
import { virgula } from "../../../lib/numeros";
import { UFS } from "../../../lib/uf";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { CidadeInput } from "../../../ui/CidadeInput";
import { CnpjStatus, JaCadastrado } from "../../../ui/CnpjStatus";
import { ErroApoio, ErroCarregar, erroDoDetalhe } from "../../../ui/ErroCarregar";
import { Button, Empty, Field, Input, Select, Switch, Tabs, Textarea } from "../../../ui/ui";
import { BuscaSelect } from "../../itens/comum";
import { enviaIBSCBS, ErroAtividades, IMUNIDADES, NATUREZAS_NFSE, type TomadorServico } from "../nfse/comum";
import { EscolhaIBSCBS } from "../nfse/EscolhaIBSCBS";
import { IMPOSTOS_NFSE, ROTULO_IMP_NFSE, tomVazioNfse, useNotaServicoForm } from "../nfse/nfseRegras";
import { ObraCampos } from "../nfse/ObraCampos";
import "../../../ui/celular/formulario.css";
import "./cel-15b.css";

type ParteNfse = "dados" | "tomador" | "servico" | "valores";

const PARTE_CAMPO = (k: string): ParteNfse => {
  if (k.startsWith("tomador")) return "tomador";
  if (k === "descricao" || k === "atividade_id" || k === "codigo_tributacao" || k === "codigo_municipal" || k === "nbs" || k === "cnae" || k.startsWith("ibscbs") || k.startsWith("obra")) return "servico";
  if (k === "valor_servicos" || k === "deducoes" || k === "descontos" || k === "aliquota_iss" || k.startsWith("impostos")) return "valores";
  return "dados";
};

export default function NfseFormCelular({ id }: { id?: string }) {
  const s = useNotaServicoForm(id);
  const saida = useSaidaSegura(s.sujo);
  const [parte, setParte] = useEstadoDaTela<ParteNfse>(`nfse-form:${id ?? "novo"}:parte`, "dados");
  const [outrosImpostos, setOutrosImpostos] = useEstadoDaTela(`nfse-form:${id ?? "novo"}:outros-impostos`, false);
  const irParaErro = useIrParaErro();

  if (id && s.existente.isLoading) {
    return (
      <div className="f15b">
        <Tela nome={`nfse-form:${id}`} topo={<Topo titulo="Editar NFS-e" aoVoltar={() => void s.nav({ to: "/fiscal/nfse" })} />}>
          <EsqueletoLista />
        </Tela>
      </div>
    );
  }
  if (id && erroDoDetalhe(s.existente)) {
    return (
      <div className="f15b">
        <Tela nome={`nfse-form:${id}`} topo={<Topo titulo="Editar NFS-e" aoVoltar={() => void s.nav({ to: "/fiscal/nfse" })} />}>
          <ErroCarregar q={s.existente} oque="a NFS-e" />
        </Tela>
      </div>
    );
  }
  if (id && s.existente.data && !s.existente.data.editavel) {
    return (
      <div className="f15b">
        <Tela nome={`nfse-form:${id}`} topo={<Topo titulo="Editar NFS-e" aoVoltar={() => void s.nav({ to: "/fiscal/nfse" })} />}>
          <Empty title="Esta NFS-e já foi enviada e não pode ser editada." text="Para alterar, cancele a nota e emita outra, ou duplique-a." action={<Link to="/fiscal/nfse/$id" params={{ id }} className="btn cel-bt">Ver a nota</Link>} />
        </Tela>
      </div>
    );
  }

  const { st, patch, erros } = s;
  const e = (k: string) => erros[k];
  const t = (k: keyof TomadorServico, v: string) => patch({ tom: { ...st.tom, [k]: v }, tocou: true });
  const chavesErro = Object.keys(erros);
  const temErroEm = (p: ParteNfse) => chavesErro.some((k) => PARTE_CAMPO(k) === p);

  const irAoPrimeiroErro = (campos: Record<string, string>) => {
    const primeiro = Object.keys(campos)[0];
    if (primeiro) setParte(PARTE_CAMPO(primeiro));
    requestAnimationFrame(() => irParaErro());
  };

  return (
    <div className="f15b" onInput={s.marcarTocou}>
      <Tela
        nome={`nfse-form:${id ?? "novo"}`}
        topo={
          <div className="cel-cabeca">
            <Topo
              titulo={id ? "Editar NFS-e" : "Nova NFS-e"}
              subtitulo={s.avisos.length > 0 ? `${s.avisos.length} pendência(s) para emitir` : "Salva como rascunho até a emissão"}
              aoVoltar={() => void s.nav({ to: "/fiscal/nfse" })}
            />
            <Tabs<ParteNfse>
              className="cel-partes"
              value={parte}
              onChange={setParte}
              items={(
                [
                  ["dados", "Dados"],
                  ["tomador", "Tomador"],
                  ["servico", "Serviço"],
                  ["valores", "Valores"],
                ] as const
              ).map(([v, label]) => ({
                value: v,
                label: temErroEm(v) ? (
                  <>
                    <Warning aria-hidden="true" weight="fill" />
                    {label}
                    <span className="sr-only"> (há campo a corrigir)</span>
                  </>
                ) : label,
              }))}
            />
          </div>
        }
        rodape={
          <RodapeTarefa
            resumo={{ rotulo: "Total líquido", valor: brl(s.tot?.liquido ?? "0") }}
            secundaria={
              s.can("fiscal.nfse.emitir")
                ? {
                    rotulo: id ? "Atualizar e emitir" : "Cadastrar e emitir",
                    aoTocar: () => void s.salvar(true, irAoPrimeiroErro, saida.liberar),
                    carregando: s.salvando,
                    // como no computador: sem natureza ou com pendência, o botão fica à vista e desabilitado
                    desabilitado: !st.natureza || s.avisos.length > 0,
                    testid: "salvar-emitir-nfse",
                  }
                : undefined
            }
            acao={{
              id: `salvar-nfse-${id ?? "novo"}`,
              rotulo: id ? "Atualizar" : "Cadastrar",
              aoTocar: () => s.salvar(false, irAoPrimeiroErro, saida.liberar),
              carregando: s.salvando,
              desabilitado: !st.natureza,
              testid: "salvar-nfse",
            }}
          />
        }
      >
        <ErroApoio consultas={[[s.config, OQUE.configNFSe]]} />

        {s.existente.data?.substitui && (
          <div className="f15b-aviso" data-tom="info" data-testid="form-substitui">
            Esta nota substitui a NFS-e nº {s.existente.data.substitui.numero_nfse || s.existente.data.substitui.numero}. Ao emitir, a Sefin cancela a original.
          </div>
        )}

        {s.config.data && s.config.data.pendencias.length > 0 && (
          <div className="f15b-aviso">
            <div className="f15b-aviso-topo">
              <Warning aria-hidden="true" />
              <span>A emissão desta loja ainda não está pronta</span>
            </div>
            <ul>{s.config.data.pendencias.map((p) => <li key={p}>{p}</li>)}</ul>
            <div className="f15b-acoes">
              <Link to="/fiscal/nfse/configuracoes" className="btn cel-bt">Configurar a emissão</Link>
            </div>
          </div>
        )}

        <p className="f15b-mudo" data-testid="avisos-form">
          {s.avisos.length > 0 ? `Para emitir falta: ${s.avisos.join("; ")}.` : "Salva como rascunho: nada é enviado à Sefin até a emissão."}
        </p>

        {/* Parte 1: Dados gerais */}
        <div role="tabpanel" aria-label="Dados" hidden={parte !== "dados"} className="f15b-form">
          <div className="cel-cartao f15b-cartao">
            <h2>Dados gerais</h2>
            <Field label={`Nº RPS · série ${s.config.data?.serie ?? ""}`} hint={id ? undefined : `Vazio = próximo (${s.proximo})`} error={e("numero")}>
              <Input className="num" inputMode="numeric" value={st.numero} placeholder={String(s.proximo)} onChange={(ev) => patch({ numero: digits(ev.target.value) })} aria-label="Número do RPS" data-testid="nfse-numero" />
            </Field>
            <Field label="Natureza da operação" req error={e("natureza")}>
              <Select value={st.natureza} onChange={(ev) => patch({ natureza: ev.target.value, tocou: true })} placeholder="Selecione a natureza" options={NATUREZAS_NFSE} aria-label="Natureza da operação" data-testid="nfse-natureza" />
            </Field>
            <Field label="Data e hora de emissão" req error={e("emissao")}>
              <Input type="datetime-local" value={st.emissao} onChange={(ev) => patch({ emissao: ev.target.value })} aria-label="Data e hora de emissão" />
            </Field>
            <Field label="Competência" hint="Início da prestação; vazio = a data de emissão" error={e("competencia")}>
              <Input type="date" value={st.competencia} onChange={(ev) => patch({ competencia: ev.target.value })} aria-label="Competência" />
            </Field>
            <Field label="Município da incidência de ISSQN" hint={`Vazio = o da loja (${s.config.data?.empresa.cidade ?? "—"})`} error={e("municipio_incidencia_nome")}>
              <Input value={st.incidenciaNome} placeholder={s.config.data?.empresa.cidade} onChange={(ev) => patch({ incidenciaNome: ev.target.value })} aria-label="Município da incidência" />
            </Field>
            <Field label="Código IBGE da incidência" hint="7 números" error={e("municipio_incidencia")}>
              <Input className="num" inputMode="numeric" value={st.incidencia} placeholder={s.config.data?.empresa.codigo_municipio} onChange={(ev) => patch({ incidencia: digits(ev.target.value, 7) })} aria-label="Código IBGE da incidência" />
            </Field>
            {st.natureza === "imune" && (
              <Field label="Tipo de imunidade" req error={e("tipo_imunidade")}>
                <Select value={st.imunidade} onChange={(ev) => patch({ imunidade: ev.target.value, tocou: true })} placeholder="Selecione o tipo" options={IMUNIDADES} aria-label="Tipo de imunidade" />
              </Field>
            )}
            {st.natureza.startsWith("susp_") && (
              <Field label="Número do processo" req error={e("processo_suspensao")}>
                <Input value={st.processo} onChange={(ev) => patch({ processo: ev.target.value })} aria-label="Número do processo" />
              </Field>
            )}
            <div className="f15b-sw-row">
              <div className="f15b-sw-tx">
                <strong>Informar local da prestação do serviço</strong>
              </div>
              <Switch checked={st.localOn} onChange={(v) => patch({ localOn: v, tocou: true })} label="Informar local da prestação do serviço" />
            </div>
            {st.localOn && (
              <Field label="Código IBGE do município da prestação" hint="7 números" error={e("municipio_prestacao")}>
                <Input className="num" inputMode="numeric" value={st.prestacao} onChange={(ev) => patch({ prestacao: digits(ev.target.value, 7) })} aria-label="Código IBGE da prestação" />
              </Field>
            )}
          </div>
        </div>

        {/* Parte 2: Tomador */}
        <div role="tabpanel" aria-label="Tomador" hidden={parte !== "tomador"} className="f15b-form">
          <div className="cel-cartao f15b-cartao">
            <h2>Tomador da NFS-e</h2>
            <p className="f15b-mudo">Busque um cliente ou preencha manualmente. É possível emitir sem identificar o tomador, exceto com ISS retido.</p>
            <BuscaSelect<{ id: string; nome: string; documento?: string }>
              label="Buscar cliente"
              placeholder="Cliente: digite nome, CPF ou CNPJ"
              buscar={(q, sinal) => buscarClientesCadastro(q, sinal).then((r) => r.map((p) => ({ id: p.id, nome: p.nome, documento: p.documento })))}
              render={(p) => (
                <>
                  {p.nome}
                  <small>{formatDoc(p.documento)}</small>
                </>
              )}
              onPick={(p) => void s.escolherCliente(p)}
            />
            {st.tom.pessoa_id && !st.editTom ? (
              <div className="f15b-item">
                <div className="f15b-item-topo">
                  <b>{st.tom.nome}</b>
                  <span className="av">{iniciais(st.tom.nome ?? "")}</span>
                </div>
                <small>{formatDoc(st.tom.documento)}</small>
                <small>{[st.tom.logradouro, st.tom.numero, st.tom.bairro, st.tom.cidade, st.tom.uf].filter(Boolean).join(", ")}</small>
                <div className="f15b-acoes">
                  <Button type="button" className="cel-bt" onClick={() => patch({ editTom: true })}>
                    <PencilSimple className="ic" />
                    Editar
                  </Button>
                  <Button type="button" className="cel-bt" onClick={() => { s.parteTom.reiniciar(); patch({ tom: tomVazioNfse(), editTom: true, tocou: true }); }} aria-label="Limpar tomador">
                    <Trash className="ic" />
                    Limpar
                  </Button>
                </div>
              </div>
            ) : (
              <div className="f15b-form">
                <Field como="div" label="CPF ou CNPJ" error={e("tomador.documento")}>
                  <Input kind="cpfcnpj" value={st.tom.documento} onChange={(ev) => { t("documento", ev.target.value); s.parteTom.digitarDocumento(ev.target.value); }} aria-label="CPF ou CNPJ do tomador" data-testid="tomador-documento" />
                  <CnpjStatus estado={s.parteTom.estado} onBuscarDeNovo={s.parteTom.buscarDeNovo} />
                  {s.jaCliente && !st.tom.pessoa_id && <JaCadastrado papel="cliente" nome={s.jaCliente.nome} onUsar={() => void s.escolherCliente({ id: s.jaCliente!.id })} />}
                </Field>
                <Field label="Razão social ou nome" error={e("tomador.nome")}>
                  <Input value={st.tom.nome} onChange={(ev) => t("nome", ev.target.value)} aria-label="Razão social do tomador" data-testid="tomador-nome" />
                </Field>
                <Field label="Inscrição municipal">
                  <Input value={st.tom.im} onChange={(ev) => t("im", ev.target.value)} aria-label="Inscrição municipal do tomador" />
                </Field>
                <div className="f15b-par">
                  <Field label="CEP" error={e("tomador.cep")}>
                    <Input kind="cep" value={st.tom.cep} onChange={(ev) => { t("cep", ev.target.value); s.parteTom.digitarCEP(ev.target.value); }} aria-label="CEP" />
                  </Field>
                  <Field label="Número">
                    <Input value={st.tom.numero} onChange={(ev) => t("numero", ev.target.value)} aria-label="Número do endereço" />
                  </Field>
                </div>
                <Field label="Logradouro">
                  <Input value={st.tom.logradouro} onChange={(ev) => t("logradouro", ev.target.value)} aria-label="Logradouro" />
                </Field>
                <div className="f15b-par">
                  <Field label="Complemento">
                    <Input value={st.tom.complemento} onChange={(ev) => t("complemento", ev.target.value)} aria-label="Complemento" />
                  </Field>
                  <Field label="Bairro">
                    <Input value={st.tom.bairro} onChange={(ev) => t("bairro", ev.target.value)} aria-label="Bairro" />
                  </Field>
                </div>
                <Field label="Cidade">
                  <CidadeInput value={st.tom.cidade ?? ""} uf={st.tom.uf} aria-label="Cidade" aoTexto={(v) => patch({ tom: { ...st.tom, cidade: v, codigo_municipio: "" } })} aoEscolher={(m) => patch({ tom: { ...st.tom, cidade: m.nome, uf: m.uf, codigo_municipio: m.codigo } })} />
                </Field>
                <div className="f15b-par">
                  <Field label="Estado" error={e("tomador.uf")}>
                    <Select value={st.tom.uf ?? ""} onChange={(ev) => t("uf", ev.target.value)} placeholder="UF" options={UFS.map((u) => ({ value: u, label: u }))} aria-label="Estado" />
                  </Field>
                  <Field label="Código IBGE" hint="7 números" error={e("tomador.codigo_municipio")}>
                    <Input className="num" inputMode="numeric" value={st.tom.codigo_municipio} onChange={(ev) => t("codigo_municipio", digits(ev.target.value, 7))} aria-label="Código IBGE do município do tomador" />
                  </Field>
                </div>
                <Field label="Telefone">
                  <Input kind="telefone" value={st.tom.telefone} onChange={(ev) => t("telefone", ev.target.value)} aria-label="Telefone" />
                </Field>
                <Field label="E-mail" error={e("tomador.email")}>
                  <Input kind="email" value={st.tom.email} onChange={(ev) => t("email", ev.target.value)} aria-label="E-mail" />
                </Field>
              </div>
            )}
          </div>
        </div>

        {/* Parte 3: Serviço e Obra */}
        <div role="tabpanel" aria-label="Serviço" hidden={parte !== "servico"} className="f15b-form">
          <div className="cel-cartao f15b-cartao">
            <h2>Serviços</h2>
            <Field label="Descrição do serviço" req error={e("descricao")}>
              <Textarea rows={3} value={st.descricao} maxLength={2000} onChange={(ev) => patch({ descricao: ev.target.value })} aria-label="Descrição do serviço" data-testid="nfse-descricao" />
            </Field>
            <Field label="Atividade de serviço" hint={(s.atividades.data ?? []).length === 0 && !s.atividades.isError ? "Cadastre atividades em Atividades de serviço" : undefined} error={e("atividade_id")}>
              <Select
                value={st.atividadeId}
                onChange={(ev) => s.escolherAtividade(ev.target.value)}
                placeholder="Sem atividade"
                options={(s.atividades.data ?? []).filter((a) => a.ativa || a.id === st.atividadeId).map((a) => ({ value: a.id, label: a.nome }))}
                aria-label="Atividade de serviço"
                data-testid="nfse-atividade"
              />
              <ErroAtividades />
            </Field>
            <div className="f15b-par">
              <Field label="Código de tributação nacional" req hint="6 números" error={e("codigo_tributacao")}>
                <Input className="num" inputMode="numeric" value={st.codTrib} onChange={(ev) => patch({ codTrib: digits(ev.target.value, 6) })} aria-label="Código de tributação nacional" data-testid="nfse-codigo" />
              </Field>
              <Field label="Código municipal" hint="3 números" error={e("codigo_municipal")}>
                <Input className="num" inputMode="numeric" value={st.codMun} onChange={(ev) => patch({ codMun: digits(ev.target.value, 3) })} aria-label="Código de tributação municipal" />
              </Field>
            </div>
            <div className="f15b-par">
              <Field label="Código NBS" hint="9 números" error={e("nbs")}>
                <Input className="num" inputMode="numeric" value={st.nbs} onChange={(ev) => patch({ nbs: digits(ev.target.value, 9) })} aria-label="Código NBS" />
              </Field>
              <Field label="CNAE" hint="7 números" error={e("cnae")}>
                <Input className="num" inputMode="numeric" value={st.cnae} onChange={(ev) => patch({ cnae: digits(ev.target.value, 7) })} aria-label="CNAE" />
              </Field>
            </div>
            <EscolhaIBSCBS
              nbs={digits(st.nbs)}
              data={st.competencia || st.emissao.slice(0, 10)}
              indOp={st.ibsInd}
              classTrib={st.ibsClass}
              onChange={(i, c) => patch({ ibsInd: i, ibsClass: c, tocou: true })}
              ativo={enviaIBSCBS(s.config.data)}
              erro={e("ibscbs_class_trib") ?? e("ibscbs_ind_op")}
            />
            <Field label="Descrição da atividade">
              <Input value={st.descAtiv} onChange={(ev) => patch({ descAtiv: ev.target.value })} aria-label="Descrição da atividade" />
            </Field>
          </div>

          {st.obraAceita && (
            <div className="f15b-aux-wrap">
              <ObraCampos obra={st.obra} onChange={(obra) => patch({ obra, tocou: true })} erro={e} />
            </div>
          )}
        </div>

        {/* Parte 4: Valores, Outros impostos e Totais */}
        <div role="tabpanel" aria-label="Valores" hidden={parte !== "valores"} className="f15b-form">
          <div className="cel-cartao f15b-cartao">
            <h2>Valores da NFS-e</h2>
            <Field label="Valor dos serviços" req error={e("valor_servicos")}>
              <Input className="num" inputMode="decimal" value={st.valor} onChange={(ev) => patch({ valor: ev.target.value })} placeholder="0,00" aria-label="Valor dos serviços" data-testid="nfse-valor" />
            </Field>
            <div className="f15b-par">
              <Field label="Valor das deduções" error={e("deducoes")}>
                <Input className="num" inputMode="decimal" value={st.deducoes} onChange={(ev) => patch({ deducoes: ev.target.value })} placeholder="0,00" aria-label="Valor das deduções" />
              </Field>
              <Field label="Descontos" hint="Incondicionado" error={e("descontos")}>
                <Input className="num" inputMode="decimal" value={st.descontos} onChange={(ev) => patch({ descontos: ev.target.value })} placeholder="0,00" aria-label="Descontos" />
              </Field>
            </div>
            <div className="f15b-par">
              <Field label="% Alíquota do ISS" error={e("aliquota_iss")}>
                <Input className="num" inputMode="decimal" value={st.aliquota} onChange={(ev) => patch({ aliquota: ev.target.value })} placeholder="0,00" aria-label="Alíquota do ISS" data-testid="nfse-aliquota" />
              </Field>
              <Field label="Valor do ISS">
                <Input className="num" value={s.tot ? brl(s.tot.iss) : ""} readOnly aria-label="Valor do ISS" />
              </Field>
            </div>
            <Field label="Base de cálculo do ISS" hint="Serviços menos deduções e descontos">
              <Input className="num" value={s.tot ? brl(s.tot.base) : ""} readOnly aria-label="Base de cálculo do ISS" />
            </Field>
            <label className="f15b-check">
              <input type="checkbox" checked={st.retido} onChange={(ev) => patch({ retido: ev.target.checked, tocou: true })} data-testid="nfse-retido" />
              <span>ISS retido pelo tomador</span>
            </label>
          </div>

          <Recolhivel titulo="Outros impostos" classe="f15b-rec" sempreMontada aberta={outrosImpostos || chavesErro.some((k) => k.startsWith("impostos."))} aoAlternar={setOutrosImpostos}>
            <div className="f15b-form">
              <p className="f15b-mudo">
                {s.semPisCofins
                  ? "IR, CSLL e INSS. Informe a alíquota ou o valor. PIS e Cofins foram extintos em 2027."
                  : "IR, CSLL, COFINS, PIS e INSS. Informe a alíquota (o valor é calculado) ou apenas o valor."}
              </p>
              {IMPOSTOS_NFSE.filter((k) => !s.semPisCofins || (k !== "cofins" && k !== "pis")).map((k) => (
                <div key={k} className="f15b-grupo">
                  <span className="f15b-rotulo">{ROTULO_IMP_NFSE[k]}</span>
                  <div className="f15b-par">
                    <Field label={`Alíquota ${ROTULO_IMP_NFSE[k]} %`} error={e(`impostos.${k}.aliquota`)}>
                      <Input className="num" inputMode="decimal" value={st.imp[k].aliquota} onChange={(ev) => patch({ imp: { ...st.imp, [k]: { ...st.imp[k], aliquota: ev.target.value } } })} placeholder="0,00" aria-label={`Alíquota ${ROTULO_IMP_NFSE[k]}`} />
                    </Field>
                    <Field label={`Valor ${ROTULO_IMP_NFSE[k]}`} error={e(`impostos.${k}.valor`)}>
                      <Input className="num" inputMode="decimal" value={st.imp[k].valor} onChange={(ev) => patch({ imp: { ...st.imp, [k]: { ...st.imp[k], valor: ev.target.value } } })} placeholder={s.tot ? virgula(s.tot[k]) : "0,00"} aria-label={`Valor ${ROTULO_IMP_NFSE[k]}`} />
                    </Field>
                  </div>
                </div>
              ))}
            </div>
          </Recolhivel>

          <div className="cel-cartao f15b-cartao">
            <h2>Totais da nota</h2>
            <dl className="f15b-dl">
              <div><dt>Valor dos serviços</dt><dd>{brl(s.tot?.servicos ?? "0")}</dd></div>
              <div><dt>Deduções</dt><dd>{brl(s.tot?.deducoes ?? "0")}</dd></div>
              <div><dt>Descontos</dt><dd>{brl(s.tot?.descontos ?? "0")}</dd></div>
              <div><dt>Base de cálculo do ISS</dt><dd>{brl(s.tot?.base ?? "0")}</dd></div>
              <div><dt>ISS</dt><dd>{brl(s.tot?.iss ?? "0")}</dd></div>
              <div><dt>Total retido</dt><dd>{brl(s.tot?.retido ?? "0")}</dd></div>
              <div className="f15b-destaque"><dt>Total líquido</dt><dd data-testid="nfse-liquido">{brl(s.tot?.liquido ?? "0")}</dd></div>
            </dl>
            <div className="f15b-sw-row">
              <div className="f15b-sw-tx">
                <strong>Descontar impostos do valor total</strong>
                <small>{s.rotuloDescontar}</small>
              </div>
              <Switch checked={st.descontar} onChange={(v) => patch({ descontar: v, tocou: true })} label={s.rotuloDescontar} />
            </div>
            {s.informativos.length > 0 && (
              <div className="f15b-aviso" data-testid="informativos-nfse">
                <ul>{s.informativos.map((a) => <li key={a}>{a}</li>)}</ul>
              </div>
            )}
            <Field label="Informações complementares" hint="Incluídas na NFS-e, junto com as da configuração da loja.">
              <textarea rows={3} value={st.info} maxLength={2000} onChange={(ev) => patch({ info: ev.target.value })} aria-label="Informações complementares" />
            </Field>
          </div>
        </div>
      </Tela>
      {saida.node}
      {s.nodeConfirm}
    </div>
  );
}
