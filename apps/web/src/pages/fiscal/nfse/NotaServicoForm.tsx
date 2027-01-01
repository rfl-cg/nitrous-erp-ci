import { CidadeInput } from "../../../ui/CidadeInput";
import { ArrowLeft, PencilSimple, Trash } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { lazy } from "react";
import { brl, digits, formatDoc, iniciais } from "../../../lib/format";
import { VistaPorModo } from "../../../lib/estado-da-tela";
import { buscarClientesCadastro } from "../../../lib/listas-apoio";
import { virgula } from "../../../lib/numeros";
import { Empty, Field, Input, Select, Spinner, Switch, Textarea } from "../../../ui/ui";
import { ErroApoio, ErroCarregar, erroDoDetalhe } from "../../../ui/ErroCarregar";
import { OQUE } from "../../../lib/nomes-apoio";
import { useSaidaSegura } from "../../../lib/saida-segura";
import { BuscaSelect } from "../../itens/comum";
import { UFS } from "../../../lib/uf";
import { EscolhaIBSCBS } from "./EscolhaIBSCBS";
import { ObraCampos } from "./ObraCampos";
import { CnpjStatus, JaCadastrado } from "../../../ui/CnpjStatus";
import { enviaIBSCBS, IMUNIDADES, NATUREZAS_NFSE, ErroAtividades, type TomadorServico } from "./comum";
import { IMPOSTOS_NFSE, ROTULO_IMP_NFSE, tomVazioNfse, useNotaServicoForm } from "./nfseRegras";

const NfseFormCelular = lazy(() => import("../celular/NfseFormCelular"));

export function NotaServicoForm({ id }: { id?: string }) {
  return <VistaPorModo celular={<NfseFormCelular id={id} />} mesa={<NotaServicoFormDeMesa id={id} />} />;
}

function NotaServicoFormDeMesa({ id }: { id?: string }) {
  const s = useNotaServicoForm(id);
  const saida = useSaidaSegura(s.sujo);

  if (id && s.existente.isLoading) return <Spinner />;
  if (id && erroDoDetalhe(s.existente)) return <ErroCarregar q={s.existente} oque="a NFS-e" />;
  if (id && s.existente.data && !s.existente.data.editavel)
    return <Empty title="Esta NFS-e já foi enviada e não pode ser editada." text="Para alterar, cancele a nota e emita outra, ou duplique-a." action={<Link to="/fiscal/nfse/$id" params={{ id }} className="btn">Ver a nota</Link>} />;

  const { st, patch, erros } = s;
  const e = (k: string) => erros[k];
  const t = (k: keyof TomadorServico, v: string) => patch({ tom: { ...st.tom, [k]: v } });

  return (
    <section className="view-form" onInput={s.marcarTocou}>
      {saida.node}
      {s.nodeConfirm}
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to="/fiscal/nfse" className="back">
              <ArrowLeft className="ic sm" /> Notas de serviços
            </Link>
          </div>
          <h1>{id ? "Editar NFS-e" : "Nova NFS-e"}</h1>
        </div>
      </div>
      {/* UX-51: a configuração da NFS-e dá o próximo RPS, a natureza e as pendências da loja */}
      <ErroApoio consultas={[[s.config, OQUE.configNFSe]]} />
      <div className="form-body" style={{ marginTop: 20, maxWidth: 1100 }}>
        {s.existente.data?.substitui && (
          <div className="note reveal" data-testid="form-substitui">
            Esta nota substitui a NFS-e nº {s.existente.data.substitui.numero_nfse || s.existente.data.substitui.numero}. Ao emitir, a Sefin cancela a original.
          </div>
        )}
        {s.config.data && s.config.data.pendencias.length > 0 && (
          <div className="note warn fis-aviso reveal">
            <b>A emissão desta loja ainda não está pronta</b>
            <ul>
              {s.config.data.pendencias.map((p) => (
                <li key={p}>{p}</li>
              ))}
            </ul>
            <Link to="/fiscal/nfse/configuracoes" className="btn" style={{ alignSelf: "flex-start", marginTop: 6 }}>
              Configurar a emissão
            </Link>
          </div>
        )}
        <section className="fsec reveal">
          <header>
            <h2>Dados gerais</h2>
            <p>RPS, natureza da operação e data de emissão.</p>
          </header>
          <div className="fgrid g4">
            <Field label={`Nº RPS · série ${s.config.data?.serie ?? ""}`} hint={id ? undefined : `Vazio = próximo (${s.proximo})`} error={e("numero")}>
              <Input className="num" value={st.numero} placeholder={String(s.proximo)} onChange={(ev) => patch({ numero: digits(ev.target.value) })} aria-label="Número do RPS" data-testid="nfse-numero" />
            </Field>
            <Field label="Natureza da operação" req span={2} error={e("natureza")}>
              <Select value={st.natureza} onChange={(ev) => patch({ natureza: ev.target.value })} placeholder="Selecione a natureza" options={NATUREZAS_NFSE} aria-label="Natureza da operação" data-testid="nfse-natureza" />
            </Field>
            <Field label="Data e hora de emissão" req error={e("emissao")}>
              <Input type="datetime-local" value={st.emissao} onChange={(ev) => patch({ emissao: ev.target.value })} aria-label="Data e hora de emissão" />
            </Field>
            <Field label="Município da incidência de ISSQN" span={2} hint={`Vazio = o da loja (${s.config.data?.empresa.cidade ?? "—"})`} error={e("municipio_incidencia_nome")}>
              <Input value={st.incidenciaNome} placeholder={s.config.data?.empresa.cidade} onChange={(ev) => patch({ incidenciaNome: ev.target.value })} aria-label="Município da incidência" />
            </Field>
            <Field label="Código IBGE da incidência" hint="7 números" error={e("municipio_incidencia")}>
              <Input className="num" value={st.incidencia} placeholder={s.config.data?.empresa.codigo_municipio} onChange={(ev) => patch({ incidencia: digits(ev.target.value, 7) })} aria-label="Código IBGE da incidência" />
            </Field>
            <Field label="Competência" hint="Início da prestação; vazio = a data de emissão" error={e("competencia")}>
              <Input type="date" value={st.competencia} onChange={(ev) => patch({ competencia: ev.target.value })} aria-label="Competência" />
            </Field>
          </div>
          {st.natureza === "imune" && (
            <div className="fgrid g4" style={{ marginTop: 12 }}>
              <Field label="Tipo de imunidade" req span={4} error={e("tipo_imunidade")}>
                <Select value={st.imunidade} onChange={(ev) => patch({ imunidade: ev.target.value })} placeholder="Selecione o tipo" options={IMUNIDADES} aria-label="Tipo de imunidade" />
              </Field>
            </div>
          )}
          {st.natureza.startsWith("susp_") && (
            <div className="fgrid g4" style={{ marginTop: 12 }}>
              <Field label="Número do processo" req span={2} error={e("processo_suspensao")}>
                <Input value={st.processo} onChange={(ev) => patch({ processo: ev.target.value })} aria-label="Número do processo" />
              </Field>
            </div>
          )}
          <div style={{ marginTop: 12 }}>
            <label className="sw-label">
              <Switch checked={st.localOn} onChange={(v) => patch({ localOn: v, tocou: true })} label="Informar local da prestação do serviço" />
              Informar local da prestação do serviço
            </label>
            {st.localOn && (
              <div className="fgrid g4" style={{ marginTop: 10 }}>
                <Field label="Código IBGE do município da prestação" hint="7 números" error={e("municipio_prestacao")}>
                  <Input className="num" value={st.prestacao} onChange={(ev) => patch({ prestacao: digits(ev.target.value, 7) })} aria-label="Código IBGE da prestação" />
                </Field>
              </div>
            )}
          </div>
        </section>

        <section className="fsec reveal">
          <header>
            <h2>Tomador da NFS-e</h2>
            <p>Busque um cliente ou preencha manualmente. É possível emitir sem identificar o tomador, exceto com ISS retido.</p>
          </header>
          <div className="addrow" style={{ marginTop: 0 }}>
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
          </div>
          {st.tom.pessoa_id && !st.editTom ? (
            <div className="fis-dest-resumo" style={{ marginTop: 12 }}>
              <span className="av">{iniciais(st.tom.nome ?? "")}</span>
              <div style={{ flex: 1 }}>
                <b>{st.tom.nome}</b>
                <small>{formatDoc(st.tom.documento)}</small>
                <small>{[st.tom.logradouro, st.tom.numero, st.tom.bairro, st.tom.cidade, st.tom.uf].filter(Boolean).join(", ")}</small>
              </div>
              <button className="btn" onClick={() => patch({ editTom: true })}>
                <PencilSimple className="ic" />
                Editar
              </button>
              <button className="icon-btn" onClick={() => { s.parteTom.reiniciar(); patch({ tom: tomVazioNfse(), editTom: true, tocou: true }); }} aria-label="Limpar tomador">
                <Trash className="ic" />
              </button>
            </div>
          ) : (
            <div className="fgrid g4" style={{ marginTop: 12 }}>
              <Field como="div" label="CPF ou CNPJ" error={e("tomador.documento")}>
                <Input kind="cpfcnpj" value={st.tom.documento} onChange={(ev) => { t("documento", ev.target.value); s.parteTom.digitarDocumento(ev.target.value); }} aria-label="CPF ou CNPJ do tomador" data-testid="tomador-documento" />
                <CnpjStatus estado={s.parteTom.estado} onBuscarDeNovo={s.parteTom.buscarDeNovo} />
                {s.jaCliente && !st.tom.pessoa_id && <JaCadastrado papel="cliente" nome={s.jaCliente.nome} onUsar={() => void s.escolherCliente({ id: s.jaCliente!.id })} />}
              </Field>
              <Field label="Razão social ou nome" span={2} error={e("tomador.nome")}>
                <Input value={st.tom.nome} onChange={(ev) => t("nome", ev.target.value)} aria-label="Razão social do tomador" data-testid="tomador-nome" />
              </Field>
              <Field label="Inscrição municipal">
                <Input value={st.tom.im} onChange={(ev) => t("im", ev.target.value)} aria-label="Inscrição municipal do tomador" />
              </Field>
              <Field label="CEP" error={e("tomador.cep")}>
                <Input kind="cep" value={st.tom.cep} onChange={(ev) => { t("cep", ev.target.value); s.parteTom.digitarCEP(ev.target.value); }} aria-label="CEP" />
              </Field>
              <Field label="Logradouro" span={2}>
                <Input value={st.tom.logradouro} onChange={(ev) => t("logradouro", ev.target.value)} aria-label="Logradouro" />
              </Field>
              <Field label="Número">
                <Input value={st.tom.numero} onChange={(ev) => t("numero", ev.target.value)} aria-label="Número do endereço" />
              </Field>
              <Field label="Complemento">
                <Input value={st.tom.complemento} onChange={(ev) => t("complemento", ev.target.value)} aria-label="Complemento" />
              </Field>
              <Field label="Bairro">
                <Input value={st.tom.bairro} onChange={(ev) => t("bairro", ev.target.value)} aria-label="Bairro" />
              </Field>
              <Field label="Cidade">
                <CidadeInput value={st.tom.cidade ?? ""} uf={st.tom.uf} aria-label="Cidade" aoTexto={(v) => patch({ tom: { ...st.tom, cidade: v, codigo_municipio: "" } })} aoEscolher={(m) => patch({ tom: { ...st.tom, cidade: m.nome, uf: m.uf, codigo_municipio: m.codigo } })} />
              </Field>
              <Field label="Estado" error={e("tomador.uf")}>
                <Select value={st.tom.uf ?? ""} onChange={(ev) => t("uf", ev.target.value)} placeholder="UF" options={UFS.map((u) => ({ value: u, label: u }))} aria-label="Estado" />
              </Field>
              <Field label="Código IBGE do município" hint="7 números" error={e("tomador.codigo_municipio")}>
                <Input className="num" value={st.tom.codigo_municipio} onChange={(ev) => t("codigo_municipio", digits(ev.target.value, 7))} aria-label="Código IBGE do município do tomador" />
              </Field>
              <Field label="Telefone">
                <Input kind="telefone" value={st.tom.telefone} onChange={(ev) => t("telefone", ev.target.value)} aria-label="Telefone" />
              </Field>
              <Field label="E-mail" span={2} error={e("tomador.email")}>
                <Input kind="email" value={st.tom.email} onChange={(ev) => t("email", ev.target.value)} aria-label="E-mail" />
              </Field>
            </div>
          )}
        </section>

        <section className="fsec reveal">
          <header>
            <h2>Serviços</h2>
            <p>Descrição e atividade dos serviços prestados. A atividade preenche os códigos e a alíquota.</p>
          </header>
          <div className="fgrid g4">
            <Field label="Descrição do serviço" req span={4} error={e("descricao")}>
              <Textarea rows={3} style={{ width: "100%" }} value={st.descricao} maxLength={2000} onChange={(ev) => patch({ descricao: ev.target.value })} aria-label="Descrição do serviço" data-testid="nfse-descricao" />
            </Field>
            <Field label="Atividade de serviço" span={2} hint={(s.atividades.data ?? []).length === 0 && !s.atividades.isError ? "Cadastre atividades na aba Atividades de serviço" : undefined} error={e("atividade_id")}>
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
            <Field label="Código de tributação nacional" req hint="6 números" error={e("codigo_tributacao")}>
              <Input className="num" value={st.codTrib} onChange={(ev) => patch({ codTrib: digits(ev.target.value, 6) })} aria-label="Código de tributação nacional" data-testid="nfse-codigo" />
            </Field>
            <Field label="Código de tributação municipal" hint="3 números, se o município exigir" error={e("codigo_municipal")}>
              <Input className="num" value={st.codMun} onChange={(ev) => patch({ codMun: digits(ev.target.value, 3) })} aria-label="Código de tributação municipal" />
            </Field>
            <Field label="Código NBS" hint="9 números" error={e("nbs")}>
              <Input className="num" value={st.nbs} onChange={(ev) => patch({ nbs: digits(ev.target.value, 9) })} aria-label="Código NBS" />
            </Field>
            <Field label="CNAE" hint="7 números" error={e("cnae")}>
              <Input className="num" value={st.cnae} onChange={(ev) => patch({ cnae: digits(ev.target.value, 7) })} aria-label="CNAE" />
            </Field>
            <EscolhaIBSCBS
              nbs={digits(st.nbs)}
              data={st.competencia || st.emissao.slice(0, 10)}
              indOp={st.ibsInd}
              classTrib={st.ibsClass}
              onChange={(i, c) => patch({ ibsInd: i, ibsClass: c })}
              ativo={enviaIBSCBS(s.config.data)}
              erro={e("ibscbs_class_trib") ?? e("ibscbs_ind_op")}
            />
            <Field label="Descrição da atividade" span={2}>
              <Input value={st.descAtiv} onChange={(ev) => patch({ descAtiv: ev.target.value })} aria-label="Descrição da atividade" />
            </Field>
          </div>
        </section>

        {st.obraAceita && <ObraCampos obra={st.obra} onChange={(obra) => patch({ obra })} erro={e} />}

        <section className="fsec reveal">
          <header>
            <h2>Valores da NFS-e</h2>
            <p>Valor dos serviços, deduções, alíquota e ISS.</p>
          </header>
          <div className="fgrid g4">
            <Field label="Valor dos serviços" req error={e("valor_servicos")}>
              <Input className="num" value={st.valor} onChange={(ev) => patch({ valor: ev.target.value })} placeholder="0,00" aria-label="Valor dos serviços" data-testid="nfse-valor" />
            </Field>
            <Field label="Valor das deduções" error={e("deducoes")}>
              <Input className="num" value={st.deducoes} onChange={(ev) => patch({ deducoes: ev.target.value })} placeholder="0,00" aria-label="Valor das deduções" />
            </Field>
            <Field label="Descontos" hint="Desconto incondicionado" error={e("descontos")}>
              <Input className="num" value={st.descontos} onChange={(ev) => patch({ descontos: ev.target.value })} placeholder="0,00" aria-label="Descontos" />
            </Field>
            <Field label="Base de cálculo do ISS" hint="Serviços menos deduções e descontos">
              <Input className="num" value={s.tot ? brl(s.tot.base) : ""} readOnly aria-label="Base de cálculo do ISS" />
            </Field>
            <Field label="% Alíquota do ISS" error={e("aliquota_iss")}>
              <Input className="num" value={st.aliquota} onChange={(ev) => patch({ aliquota: ev.target.value })} placeholder="0,00" aria-label="Alíquota do ISS" data-testid="nfse-aliquota" />
            </Field>
            <Field label="Valor do ISS">
              <Input className="num" value={s.tot ? brl(s.tot.iss) : ""} readOnly aria-label="Valor do ISS" />
            </Field>
            <div style={{ alignSelf: "end", paddingBottom: 6 }}>
              <label style={{ display: "flex", gap: 8, alignItems: "center", fontSize: 13 }}>
                <input type="checkbox" checked={st.retido} onChange={(ev) => patch({ retido: ev.target.checked })} data-testid="nfse-retido" />
                ISS retido pelo tomador
              </label>
            </div>
          </div>
        </section>

        <section className="fsec reveal">
          <header>
            <h2>Outros impostos</h2>
            <p>
              {s.semPisCofins
                ? "IR, CSLL e INSS. Informe a alíquota (o valor é calculado) ou apenas o valor. PIS e Cofins foram extintos em 2027 e não são incluídos na nota."
                : "IR, CSLL, COFINS, PIS e INSS. Informe a alíquota (o valor é calculado) ou apenas o valor."}
            </p>
          </header>
          {IMPOSTOS_NFSE.filter((k) => !s.semPisCofins || (k !== "cofins" && k !== "pis")).map((k) => (
            <div className="nfse-imp" key={k}>
              <b>{ROTULO_IMP_NFSE[k]}</b>
              <Field label={`Alíquota ${ROTULO_IMP_NFSE[k]} %`} error={e(`impostos.${k}.aliquota`)}>
                <Input className="num" value={st.imp[k].aliquota} onChange={(ev) => patch({ imp: { ...st.imp, [k]: { ...st.imp[k], aliquota: ev.target.value } } })} placeholder="0,00" aria-label={`Alíquota ${ROTULO_IMP_NFSE[k]}`} />
              </Field>
              <Field label={`Valor ${ROTULO_IMP_NFSE[k]}`} error={e(`impostos.${k}.valor`)}>
                <Input className="num" value={st.imp[k].valor} onChange={(ev) => patch({ imp: { ...st.imp, [k]: { ...st.imp[k], valor: ev.target.value } } })} placeholder={s.tot ? virgula(s.tot[k]) : "0,00"} aria-label={`Valor ${ROTULO_IMP_NFSE[k]}`} />
              </Field>
            </div>
          ))}
        </section>

        <section className="fsec reveal">
          <header>
            <h2>Confira os totais da nota</h2>
            <p>Calculados pelos valores e impostos da NFS-e.</p>
          </header>
          <div className="fis-total">
            <div>
              <small>Total líquido · valor que o tomador paga</small>
              <b data-testid="nfse-liquido">{brl(s.tot?.liquido ?? "0")}</b>
            </div>
            <label className="sw-label">
              <Switch checked={st.descontar} onChange={(v) => patch({ descontar: v, tocou: true })} label={s.rotuloDescontar} />
              {s.rotuloDescontar}
            </label>
          </div>
          <div className="nfse-totais">
            {(
              [
                ["Valor dos serviços", s.tot?.servicos],
                ["Deduções", s.tot?.deducoes],
                ["Descontos", s.tot?.descontos],
                ["Base de cálculo do ISS", s.tot?.base],
                ["ISS", s.tot?.iss],
                ["Total retido", s.tot?.retido],
              ] as const
            ).map(([r, v]) => (
              <div key={r}>
                <small>{r}</small>
                <b>{brl(v ?? "0")}</b>
              </div>
            ))}
          </div>
          {s.informativos.length > 0 && (
            <div className="note warn fis-aviso reveal" style={{ marginTop: 14 }} data-testid="informativos-nfse">
              <ul>
                {s.informativos.map((a) => (
                  <li key={a}>{a}</li>
                ))}
              </ul>
            </div>
          )}
          <div style={{ marginTop: 14 }}>
            <Field label="Informações complementares" hint="Incluídas na NFS-e, junto com as da configuração da loja.">
              <textarea rows={3} style={{ width: "100%" }} value={st.info} maxLength={2000} onChange={(ev) => patch({ info: ev.target.value })} aria-label="Informações complementares" />
            </Field>
          </div>
        </section>
      </div>
      <div className="savebar" style={{ marginLeft: 0, maxWidth: 1100 }}>
        <span className="muted" data-testid="avisos-form">
          {s.avisos.length > 0 ? `Para emitir falta: ${s.avisos.join("; ")}.` : "Salva como rascunho: nada é enviado à Sefin até a emissão."}
        </span>
        <div className="actions">
          <Link to="/fiscal/nfse" className="btn ghost">
            Cancelar
          </Link>
          {s.can("fiscal.nfse.emitir") && (
            <button className="btn" onClick={() => void s.salvar(true, undefined, saida.liberar)} disabled={s.salvando || !st.natureza || s.avisos.length > 0} data-testid="salvar-emitir-nfse">
              {id ? "Atualizar e emitir" : "Cadastrar e emitir"}
            </button>
          )}
          <button className="btn primary" onClick={() => void s.salvar(false, undefined, saida.liberar)} disabled={s.salvando || !st.natureza} data-testid="salvar-nfse">
            {s.salvando ? "Salvando…" : id ? "Atualizar" : "Cadastrar"}
          </button>
        </div>
      </div>
    </section>
  );
}
