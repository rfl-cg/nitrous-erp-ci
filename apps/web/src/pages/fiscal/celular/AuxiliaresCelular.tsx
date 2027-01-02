// Cadastros e configurações fiscais no celular (CEL-15B, `/fiscal/auxiliares`).
// Usa os mesmos hooks de `auxiliaresRegras.ts` (regra 8). Senha do certificado e CSC ficam só em `useState` local.
import { DotsThreeVertical, Eye, PencilSimple, Plus, ShieldCheck, Trash, UploadSimple, X } from "@phosphor-icons/react";
import { lazy, Suspense, useId, useState } from "react";
import { contagem, dataHoraBR, digits, formatarNCM, formatDoc, maskCNPJ } from "../../../lib/format";
import { OQUE } from "../../../lib/nomes-apoio";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { UFS } from "../../../lib/uf";
import { Folha, FolhaDeAcoes } from "../../../ui/celular/Folha";
import { BuscaCelular, ListaCelular, TotalDaLista } from "../../../ui/celular/ListaCelular";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { CnpjStatus } from "../../../ui/CnpjStatus";
import { CampoCFOP, CampoNCM } from "../../../ui/CodigosOficiais";
import { ErroApoio, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../../ui/ErroCarregar";
import { SenhaInput } from "../../../ui/SenhaInput";
import { Button, Empty, Field, Input, Select, Spinner, Tabs } from "../../../ui/ui";
import { radiosTeclado } from "../../../ui/useAbasTeclado";
import { RegrasFiscais } from "../../itens/ItemForm";
import { ORIGENS } from "../../itens/comum";
import {
  ABAS_AUX,
  COM_CREDITO,
  COM_ICMS_PROPRIO,
  COM_REDUCAO,
  COM_ST,
  errosDoEditorNCM,
  regraVazia,
  useAbaFiscalAux,
  useCertificadoAux,
  useIntermediadoresAux,
  useNaturezasAux,
  useRegrasNCMAux,
  useTributacoesAux,
  type AbaTrib,
  type PadraoLoja,
  type RegraNCMItem,
} from "../auxiliaresRegras";
import { Configuracoes, rotuloSituacaoCertificado } from "../Auxiliares";
import { ATENDIMENTOS, CSOSN_ICMS, CST_IBSCBS, CST_ICMS, CST_IPI, CST_PISCOFINS, FINALIDADES, PADROES_NATUREZA, rotuloPadrao, type Grupo, type Intermediador, type Natureza, type Regra } from "../comum";
import { EstadoSemConexao15B } from "./comum-15b";
import "../../../ui/celular/formulario.css";
import "./cel-15b.css";

const TransacoesPagamento = lazy(() => import("../TransacoesPagamento").then((m) => ({ default: m.TransacoesPagamento })));
const Homologacao = lazy(() => import("../Homologacao").then((m) => ({ default: m.Homologacao })));
const ModelosEmailNota = lazy(() => import("../ModelosEmailNota").then((m) => ({ default: m.ModelosEmailNota })));
const RecursosNFe = lazy(() => import("../RecursosNFe").then((m) => ({ default: m.RecursosNFe })));

function NaturezasCelular() {
  const s = useNaturezasAux(true);
  const [alvo, setAlvo] = useState<Natureza | null>(null);
  const fechar = useFecharComPergunta(s.sujo, s.fechar);
  const idNome = useId();
  const itens = s.lista.data?.items ?? [];
  const semRede = !s.lista.data && (s.lista.isPaused || (s.lista.isError && ehErroDeRede(s.lista.error)));
  const v = s.edit?.v;
  const ro = !!s.edit?.somenteLeitura;

  return (
    <div className="f15b-grupo">
      <BuscaCelular valor={s.q} aoMudar={s.setQ} rotulo="Buscar natureza por nome" />
      {s.can("fiscal.auxiliares.criar") && (
        <div className="f15b-acoes">
          <Button type="button" className="cel-bt primary" onClick={() => s.abrir()} data-testid="nova-natureza">
            <Plus className="ic" />
            Nova natureza de operação
          </Button>
        </div>
      )}
      {semRede ? (
        <EstadoSemConexao15B detalhe="As naturezas de operação exigem conexão." aoTentar={() => void s.lista.refetch()} />
      ) : (
        <>
          {!s.lista.isLoading && <TotalDaLista rotulo="Registros" valor={contagem(s.lista.data?.total ?? itens.length, "natureza", "naturezas")} />}
          <ListaCelular<Natureza>
            consulta={s.lista}
            rotulo="Naturezas de operações"
            itens={itens}
            chave={(n) => n.id}
            oque="as naturezas de operação"
            vazio={<Empty title="Nenhuma natureza de operação" text="Cadastre a natureza para definir tributação e CFOPs das notas." />}
            linha={(n) => (
              <li key={n.id} className="cel-linha" data-testid="linha-natureza">
                <button type="button" className="cel-linha-alvo" aria-haspopup="dialog" onClick={() => s.abrir(n, !s.can("fiscal.auxiliares.editar"))}>
                  <span className="cel-linha-texto">
                    <span className="cel-linha-titulo">{n.nome}</span>
                    <span className="cel-linha-sec">{[n.grupo_nome, `CFOP ${n.cfop_interno} · ${n.cfop_interestadual}`].filter(Boolean).join(" · ")}</span>
                  </span>
                  {n.padrao && (
                    <span className="cel-linha-fim">
                      <span className="cel-situacao" data-tom="info">{rotuloPadrao(n.padrao)}</span>
                    </span>
                  )}
                </button>
                <button type="button" className="cel-topo-bt" aria-label={`Ações de ${n.nome}`} onClick={() => setAlvo(n)}>
                  <DotsThreeVertical aria-hidden="true" />
                </button>
              </li>
            )}
          />
        </>
      )}

      <FolhaDeAcoes
        aberta={!!alvo}
        titulo={alvo?.nome ?? "Ações"}
        onFechar={() => setAlvo(null)}
        acoes={alvo ? [
          { rotulo: "Visualizar", icone: Eye, aoTocar: () => s.abrir(alvo, true) },
          ...(s.can("fiscal.auxiliares.editar") ? [{ rotulo: "Editar", icone: PencilSimple, aoTocar: () => s.abrir(alvo) }] : []),
          ...(s.can("fiscal.auxiliares.excluir") ? [{ rotulo: "Excluir", icone: Trash, perigo: true, aoTocar: () => void s.excluir(alvo) }] : []),
        ] : []}
      />

      <Folha
        aberta={!!s.edit}
        titulo={ro ? "Natureza de operação" : s.edit?.id ? "Editar natureza de operação" : "Nova natureza de operação"}
        onFechar={() => void fechar.pedir()}
        rodape={
          ro ? (
            <Button type="button" className="cel-bt alto" onClick={s.fechar}>Fechar</Button>
          ) : (
            <>
              <Button type="button" className="cel-bt ghost alto" onClick={() => void fechar.pedir()}>Cancelar</Button>
              <Button type="button" className="cel-bt primary alto" onClick={() => void s.salvar()} carregando={s.ocupado} data-testid="salvar-natureza">
                {s.edit?.id ? "Atualizar" : "Cadastrar"}
              </Button>
            </>
          )
        }
      >
        {v && (
          <fieldset disabled={ro} className="f15b-folha f15b-form" style={{ border: 0, padding: 0, margin: 0 }}>
            <span ref={fechar.ref} hidden />
            <span className="sr-only" role="status">{s.aviso}</span>
            <Field label="Nome" req error={s.erros.nome} hint={s.aviso} errorId={idNome}>
              <Input value={v.nome} onChange={(e) => s.set({ nome: e.target.value })} aria-label="Nome da natureza" aria-describedby={s.aviso ? idNome : undefined} />
            </Field>
            <div className="f15b-par">
              <Field label="Padrão">
                <Select value={v.padrao ?? ""} onChange={(e) => s.set({ padrao: e.target.value as "venda" })} options={PADROES_NATUREZA} aria-label="Padrão" />
              </Field>
              <Field label="Tipo" req>
                <Select value={v.tipo} onChange={(e) => s.set({ tipo: e.target.value as "saida" })} options={[{ value: "saida", label: "Saída" }, { value: "entrada", label: "Entrada" }]} aria-label="Tipo" />
              </Field>
            </div>
            <Field label="Finalidade de emissão" req>
              <Select value={String(v.finalidade)} onChange={(e) => s.set({ finalidade: Number(e.target.value) as 1 })} options={FINALIDADES} aria-label="Finalidade" />
            </Field>
            <div className="f15b-par">
              <Field label="Consumidor final" req>
                <Select value={v.consumidor_final ? "1" : "0"} onChange={(e) => s.set({ consumidor_final: e.target.value === "1" })} options={[{ value: "1", label: "Sim" }, { value: "0", label: "Não" }]} aria-label="Consumidor final" />
              </Field>
              <Field label="Tipo de atendimento" req>
                <Select value={String(v.atendimento)} onChange={(e) => s.set({ atendimento: Number(e.target.value) })} options={ATENDIMENTOS} aria-label="Atendimento" />
              </Field>
            </div>
            <Field label="Grupo de tributação" req error={s.erros.grupo_id}>
              <Select value={v.grupo_id} onChange={(e) => s.set({ grupo_id: e.target.value })} placeholder="Selecione o grupo" options={(s.grupos.data ?? []).map((g) => ({ value: g.id, label: g.nome }))} aria-label="Grupo de tributação" />
              <ErroApoio consultas={[[s.grupos, OQUE.gruposTrib]]} />
            </Field>
            <div className="f15b-par">
              <Field label="CFOP interno" req error={s.erros.cfop_interno} como="div">
                <CampoCFOP titulo="Buscar CFOP na tabela (operação interna)" direcao={v.tipo} onEscolher={(cfop_interno) => s.set({ cfop_interno })}>
                  <Input value={v.cfop_interno} maxLength={4} onChange={(e) => s.set({ cfop_interno: digits(e.target.value) })} aria-label="CFOP interno" />
                </CampoCFOP>
              </Field>
              <Field label="CFOP interestadual" req error={s.erros.cfop_interestadual} como="div">
                <CampoCFOP titulo="Buscar CFOP na tabela (operação interestadual)" direcao={v.tipo} onEscolher={(cfop_interestadual) => s.set({ cfop_interestadual })}>
                  <Input value={v.cfop_interestadual} maxLength={4} onChange={(e) => s.set({ cfop_interestadual: digits(e.target.value) })} aria-label="CFOP interestadual" />
                </CampoCFOP>
              </Field>
            </div>
            <Field label="Informações complementares">
              <textarea rows={3} value={v.info_complementar ?? ""} onChange={(e) => s.set({ info_complementar: e.target.value })} aria-label="Informações complementares da natureza" />
            </Field>
            <div className="f15b-grupo">
              <span className="f15b-rotulo">Lojas da natureza ({v.lojas.length} de {s.lojas.length})</span>
              {s.erros.lojas && <small className="err">{s.erros.lojas}</small>}
              {s.lojas.map((l) => (
                <label key={l.id} className="f15b-check">
                  <input
                    type="checkbox"
                    checked={v.lojas.includes(l.id)}
                    onChange={(e) => s.set(e.target.checked
                      ? { lojas: [...v.lojas, l.id] }
                      : { lojas: v.lojas.filter((x) => x !== l.id), padroes_por_loja: (v.padroes_por_loja ?? []).filter((x) => x.loja_id !== l.id) })}
                  />
                  <span>{l.nome}<small>{v.lojas.includes(l.id) ? "Disponível nesta loja" : "Não disponível"}</small></span>
                </label>
              ))}
            </div>
            {s.lojas.some((l) => v.lojas.includes(l.id)) && (
              <div className="f15b-grupo">
                <span className="f15b-rotulo">Padrões por loja</span>
                {s.erros.padroes_por_loja && <small className="err">{s.erros.padroes_por_loja}</small>}
                {s.lojas.filter((l) => v.lojas.includes(l.id)).map((l) => (
                  <Field key={l.id} label={l.nome}>
                    <Select
                      aria-label={`Padrão em ${l.nome}`}
                      options={PADROES_NATUREZA}
                      value={v.padroes_por_loja?.find((x) => x.loja_id === l.id)?.padrao ?? ""}
                      onChange={(e) => {
                        const padrao = e.target.value as PadraoLoja | "";
                        const demais = (v.padroes_por_loja ?? []).filter((x) => x.loja_id !== l.id);
                        s.set({ padroes_por_loja: padrao ? [...demais, { loja_id: l.id, padrao }] : demais });
                      }}
                    />
                  </Field>
                ))}
              </div>
            )}
          </fieldset>
        )}
      </Folha>
      {fechar.node}
      {s.node}
    </div>
  );
}

function TributacoesCelular() {
  const s = useTributacoesAux(true);
  const [alvo, setAlvo] = useState<Grupo | null>(null);
  const fechar = useFecharComPergunta(s.sujo, s.fechar);
  const itens = s.lista.data?.items ?? [];
  const semRede = !s.lista.data && (s.lista.isPaused || (s.lista.isError && ehErroDeRede(s.lista.error)));
  const ro = !!s.edit?.somenteLeitura;
  const r = s.edit?.regras[s.sel];
  const normal = s.config.data?.crt === 2 || s.config.data?.crt === 3;
  const simplesNacional = s.config.data?.crt === 1;
  const gerais = s.edit?.regras.filter((x) => x.ufs.length === 0) ?? [];
  const sitICMS = r?.icms.situacao ?? "";
  const misto = s.edit?.regras.some((x) => x.icms.situacao.length === 2) && s.edit.regras.some((x) => x.icms.situacao.length === 3);
  const baseICMS = normal ? CST_ICMS : CSOSN_ICMS;
  const outroICMS = normal ? CSOSN_ICMS : CST_ICMS;
  const opsICMS = [...baseICMS, ...outroICMS.filter((o) => misto || o.value === sitICMS)];

  const campoICMS = (k: keyof Regra["icms"], rot: string) =>
    r && (
      <Field label={rot} error={s.erros[`regras[${s.sel}].icms.${k}`]}>
        <Input className="num" inputMode="decimal" value={String(r.icms[k] ?? "")} onChange={(e) => s.setR({ icms: { ...r.icms, [k]: e.target.value } })} aria-label={rot} />
      </Field>
    );

  const blocoPC = (k: "pis" | "cofins") =>
    r && (
      <div className="f15b-form">
        <Field label="Situação tributária" req error={s.erros[`regras[${s.sel}].${k}.situacao`]}>
          <Select value={r[k].situacao} onChange={(e) => s.setR({ [k]: { ...r[k], situacao: e.target.value } })} placeholder="Selecione" options={CST_PISCOFINS} aria-label={`Situação do ${k.toUpperCase()}`} />
        </Field>
        <Field label="Alíquota (%)">
          <Input className="num" inputMode="decimal" value={r[k].aliquota ?? ""} onChange={(e) => s.setR({ [k]: { ...r[k], aliquota: e.target.value } })} aria-label={`Alíquota do ${k.toUpperCase()}`} />
        </Field>
      </div>
    );

  const blocoIBS = (k: "cbs" | "ibs_estadual" | "ibs_municipal", titulo: string) =>
    r && (
      <div className="f15b-grupo">
        <span className="f15b-rotulo">{titulo}</span>
        <div className="f15b-par">
          {(["aliquota", "diferimento", "reducao"] as const).map((c) => (
            <Field key={c} label={{ aliquota: "Alíquota (%)", diferimento: "Diferimento (%)", reducao: "Redução (%)" }[c]}>
              <Input className="num" inputMode="decimal" value={r.ibscbs[k][c] ?? ""} onChange={(e) => s.setR({ ibscbs: { ...r.ibscbs, [k]: { ...r.ibscbs[k], [c]: e.target.value } } })} aria-label={`${titulo}: ${c}`} />
            </Field>
          ))}
        </div>
      </div>
    );

  return (
    <div className="f15b-grupo">
      <ErroOpcoes q={s.config} oque="o regime tributário da empresa" />
      {!!s.config.data?.avisos_virada?.length && (
        <div className="f15b-aviso" role="status" data-testid="aviso-virada">
          {s.config.data.avisos_virada.map((a) => <span key={a}>{a}</span>)}
        </div>
      )}
      <BuscaCelular valor={s.q} aoMudar={s.setQ} rotulo="Buscar grupo por nome" />
      {s.can("fiscal.auxiliares.criar") && (
        <div className="f15b-acoes">
          <Button type="button" className="cel-bt primary" onClick={() => s.abrir()} data-testid="novo-grupo">
            <Plus className="ic" />
            Novo grupo de tributação
          </Button>
        </div>
      )}
      {semRede ? (
        <EstadoSemConexao15B detalhe="Os grupos de tributação exigem conexão." aoTentar={() => void s.lista.refetch()} />
      ) : (
        <>
          {!s.lista.isLoading && <TotalDaLista rotulo="Registros" valor={contagem(s.lista.data?.total ?? itens.length, "grupo", "grupos")} />}
          <ListaCelular<Grupo>
            consulta={s.lista}
            rotulo="Tributações"
            itens={itens}
            chave={(g) => g.id}
            oque="os grupos de tributação"
            vazio={<Empty title="Nenhum grupo de tributação" text="Crie grupos de ICMS, IPI, PIS, COFINS e IBS/CBS para reutilizar nas notas." />}
            linha={(g) => (
              <li key={g.id} className="cel-linha" data-testid="linha-grupo">
                <button type="button" className="cel-linha-alvo" aria-haspopup="dialog" onClick={() => s.abrir(g, !s.can("fiscal.auxiliares.editar"))}>
                  <span className="cel-linha-texto">
                    <span className="cel-linha-titulo">{g.nome}</span>
                    <span className="cel-linha-sec">
                      {g.regras.length === 1 ? "Qualquer estado" : `${g.regras.length} regras (${g.regras.filter((x) => x.ufs.length).map((x) => x.ufs.join(", ")).join(" · ")})`}
                      {" · "}
                      {contagem(g.em_naturezas, "natureza", "naturezas")} · {contagem(g.em_itens, "produto", "produtos")}
                    </span>
                  </span>
                </button>
                <button type="button" className="cel-topo-bt" aria-label={`Ações de ${g.nome}`} onClick={() => setAlvo(g)}>
                  <DotsThreeVertical aria-hidden="true" />
                </button>
              </li>
            )}
          />
        </>
      )}

      <FolhaDeAcoes
        aberta={!!alvo}
        titulo={alvo?.nome ?? "Ações"}
        onFechar={() => setAlvo(null)}
        acoes={alvo ? [
          { rotulo: "Visualizar", icone: Eye, aoTocar: () => s.abrir(alvo, true) },
          ...(s.can("fiscal.auxiliares.editar") ? [{ rotulo: "Editar", icone: PencilSimple, aoTocar: () => s.abrir(alvo) }] : []),
          ...(s.can("fiscal.auxiliares.excluir") ? [{ rotulo: "Excluir", icone: Trash, perigo: true, aoTocar: () => void s.excluir(alvo) }] : []),
        ] : []}
      />

      <Folha
        aberta={!!s.edit}
        titulo={ro ? "Grupo de tributação" : s.edit?.id ? "Editar grupo de tributação" : "Novo grupo de tributação"}
        onFechar={() => void fechar.pedir()}
        rodape={
          ro ? (
            <Button type="button" className="cel-bt alto" onClick={s.fechar}>Fechar</Button>
          ) : (
            <>
              <Button type="button" className="cel-bt ghost alto" onClick={() => void fechar.pedir()}>Cancelar</Button>
              <Button type="button" className="cel-bt primary alto" onClick={() => void s.salvar()} carregando={s.ocupado} data-testid="salvar-grupo">
                {s.edit?.id ? "Atualizar" : "Cadastrar"}
              </Button>
            </>
          )
        }
      >
        {s.edit && r && (
          <fieldset disabled={ro} className="f15b-folha f15b-form" style={{ border: 0, padding: 0, margin: 0 }}>
            <span ref={fechar.ref} hidden />
            <Field label="Nome do grupo" req error={s.erros.nome}>
              <Input value={s.edit.nome} onChange={(e) => s.setEdit({ ...s.edit!, nome: e.target.value })} placeholder="Ex.: Simples Nacional" aria-label="Nome do grupo" />
            </Field>
            {s.erros.regras && <small className="err">{s.erros.regras}</small>}
            <div className="f15b-pilulas">
              {s.edit.regras.map((x, i) => (
                <button key={i} type="button" className={`chip ${i === s.sel ? "on" : ""}`} onClick={() => s.setSel(i)}>
                  {x.ufs.length === 0 ? "Qualquer estado" : x.ufs.join(", ")}
                </button>
              ))}
              {!ro && (
                <button
                  type="button"
                  className="chip"
                  onClick={() => {
                    const doRegime = s.edit!.regras.filter((x) => x.icms.situacao.length === (normal ? 2 : 3));
                    const usados = doRegime.flatMap((x) => x.ufs);
                    const livre = UFS.find((u) => !usados.includes(u)) ?? "AC";
                    const origem = doRegime.find((x) => x.ufs.length === 0) ?? doRegime[0];
                    const nova = origem ? { ...structuredClone(origem), ufs: [livre] } : regraVazia([livre]);
                    if (!origem && normal) nova.icms.situacao = "00";
                    s.setEdit({ ...s.edit!, regras: [...s.edit!.regras, nova] });
                    s.setSel(s.edit!.regras.length);
                    s.setAba("estados");
                  }}
                >
                  <Plus className="ic" />
                  Regra por estado
                </button>
              )}
              {!ro && gerais.length === 1 && (
                <button
                  type="button"
                  className="chip"
                  onClick={() => {
                    const nova = regraVazia();
                    nova.icms.situacao = gerais[0].icms.situacao.length === 3 ? "00" : "102";
                    s.setEdit({ ...s.edit!, regras: [...s.edit!.regras, nova] });
                    s.setSel(s.edit!.regras.length);
                    s.setAba("icms");
                  }}
                >
                  <Plus className="ic" />
                  Outro regime
                </button>
              )}
              {!ro && (r.ufs.length > 0 || gerais.length > 1) && (
                <button type="button" className="chip" onClick={() => { s.setEdit({ ...s.edit!, regras: s.edit!.regras.filter((_, i) => i !== s.sel) }); s.setSel(0); }}>
                  <X className="ic" />
                  Remover regra
                </button>
              )}
            </div>
            <Tabs
              className="cel-partes f15b-abas"
              value={s.aba}
              onChange={(v) => s.setAba(v as AbaTrib)}
              items={[
                { value: "icms", label: "ICMS" },
                { value: "ipi", label: "IPI" },
                { value: "pis", label: "PIS" },
                { value: "cofins", label: "COFINS" },
                { value: "ibscbs", label: "IBS/CBS" },
                { value: "estados", label: "Estados" },
              ]}
            />
            {s.aba === "icms" && (
              <div className="f15b-form">
                <Field label={sitICMS.length === 2 ? "Situação tributária (CST)" : "Situação tributária (CSOSN)"} req error={s.erros[`regras[${s.sel}].icms.situacao`]}>
                  <Select value={sitICMS} onChange={(e) => s.setR({ icms: { ...r.icms, situacao: e.target.value } })} placeholder="Selecione" options={opsICMS} aria-label="Situação tributária do ICMS" data-testid="icms-situacao" />
                </Field>
                <Field label="Origem" req>
                  <Select value={String(r.icms.origem)} onChange={(e) => s.setR({ icms: { ...r.icms, origem: Number(e.target.value) } })} options={ORIGENS.map((o, i) => ({ value: String(i), label: o }))} aria-label="Origem" />
                </Field>
                <div className="f15b-par">
                  {COM_ICMS_PROPRIO.includes(sitICMS) && campoICMS("aliquota", "Alíquota do ICMS (%)")}
                  {["201", "202", "203"].includes(sitICMS) && campoICMS("aliquota", "Alíquota própria p/ dedução ST (%)")}
                  {COM_REDUCAO.includes(sitICMS) && campoICMS("reducao", "Redução da base (%)")}
                  {COM_ST.includes(sitICMS) && campoICMS("mva", "MVA da ST (%)")}
                  {COM_ST.includes(sitICMS) && campoICMS("aliquota_st", "Alíquota do ICMS ST (%)")}
                  {COM_ST.includes(sitICMS) && campoICMS("reducao_st", "Redução da base da ST (%)")}
                  {COM_ICMS_PROPRIO.includes(sitICMS) && campoICMS("aliquota_fcp", "FCP (%)")}
                  {sitICMS === "51" && campoICMS("diferimento", "Diferimento (%)")}
                  {COM_CREDITO.includes(sitICMS) && campoICMS("aliquota_credito", "Crédito do Simples (%)")}
                </div>
                <label className="f15b-check">
                  <input type="checkbox" checked={!simplesNacional && !!r.icms.partilha_interestadual} disabled={simplesNacional} onChange={(e) => s.setR({ icms: { ...r.icms, partilha_interestadual: e.target.checked } })} data-testid="icms-partilha" />
                  <span>Informar partilha de ICMS interestadual{simplesNacional ? " (indisponível no Simples Nacional)" : ""}</span>
                </label>
                {!simplesNacional && r.icms.partilha_interestadual && (
                  <div className="f15b-form">
                    {campoICMS("aliquota_destino", "Alíquota interna do destino (%)")}
                    <Field label="Base do DIFAL">
                      <Select
                        value={r.icms.base_difal ?? ""}
                        onChange={(e) => s.setR({ icms: { ...r.icms, base_difal: (e.target.value || undefined) as "unica" | "dupla" | undefined } })}
                        options={[{ value: "", label: "Padrão da UF de destino (única)" }, { value: "unica", label: "Única" }, { value: "dupla", label: "Dupla" }]}
                        aria-label="Base do DIFAL"
                        data-testid="icms-base-difal"
                      />
                    </Field>
                    <label className="f15b-check">
                      <input type="checkbox" checked={!!r.icms.fcp_destino_tabela} onChange={(e) => s.setR({ icms: { ...r.icms, fcp_destino_tabela: e.target.checked } })} />
                      <span>Usar o FCP geral da UF de destino</span>
                    </label>
                  </div>
                )}
                {["00", "20", "101", "102", "103"].includes(sitICMS) && (
                  <label className="f15b-check">
                    <input type="checkbox" checked={!!r.icms.st_retida_manual} onChange={(e) => s.setR({ icms: { ...r.icms, st_retida_manual: e.target.checked } })} data-testid="icms-st-retida-manual" />
                    <span>Manter esta situação mesmo com ICMS-ST retido na compra</span>
                  </label>
                )}
                <label className="f15b-check">
                  <input type="checkbox" checked={!!r.icms.descontar_desonerado} onChange={(e) => s.setR({ icms: { ...r.icms, descontar_desonerado: e.target.checked } })} />
                  <span>Descontar ICMS desonerado no total da nota</span>
                </label>
                <Field label="Tributos aproximados (%)" error={s.erros[`regras[${s.sel}].tributos_aprox_pct`]}>
                  <Input className="num" inputMode="decimal" value={r.tributos_aprox_pct ?? ""} onChange={(e) => s.setR({ tributos_aprox_pct: e.target.value })} aria-label="Tributos aproximados" />
                </Field>
              </div>
            )}
            {s.aba === "ipi" && (
              <div className="f15b-form">
                <Field label="Situação tributária" error={s.erros[`regras[${s.sel}].ipi.situacao`]}>
                  <Select value={r.ipi.situacao} onChange={(e) => s.setR({ ipi: { ...r.ipi, situacao: e.target.value } })} options={CST_IPI} aria-label="Situação do IPI" />
                </Field>
                {r.ipi.situacao !== "" && (
                  <div className="f15b-par">
                    <Field label="Alíquota (%)">
                      <Input className="num" inputMode="decimal" value={r.ipi.aliquota ?? ""} onChange={(e) => s.setR({ ipi: { ...r.ipi, aliquota: e.target.value } })} aria-label="Alíquota do IPI" />
                    </Field>
                    <Field label="Enquadramento legal">
                      <Input value={r.ipi.enquadramento ?? ""} maxLength={3} onChange={(e) => s.setR({ ipi: { ...r.ipi, enquadramento: e.target.value } })} aria-label="Enquadramento do IPI" />
                    </Field>
                  </div>
                )}
              </div>
            )}
            {s.aba === "pis" && blocoPC("pis")}
            {s.aba === "cofins" && blocoPC("cofins")}
            {s.aba === "ibscbs" && (
              <div className="f15b-form">
                <div className="f15b-aviso" data-tom="info" data-testid="ajuda-aliquotas-ibscbs">
                  <span>Deixe a alíquota em branco para usar a oficial da data da nota:</span>
                  <ul>
                    <li>2026 (teste): CBS 0,9% e IBS 0,1%.</li>
                    <li>2027: CBS 10,4% e IBS 0,05% do estado + 0,05% do município.</li>
                    <li>2028: IBS 0,05% + 0,05%. A CBS de 2028 ainda não foi publicada: informe-a após a publicação.</li>
                  </ul>
                  <span>No Simples Nacional, a nota usa as alíquotas do PGDAS (aba Configurações), não as desta tela.</span>
                </div>
                <Field label="Situação tributária" req>
                  <Select value={r.ibscbs.situacao} onChange={(e) => s.setR({ ibscbs: { ...r.ibscbs, situacao: e.target.value } })} options={CST_IBSCBS} aria-label="Situação do IBS/CBS" />
                </Field>
                <Field label="Classificação tributária">
                  <Input value={r.ibscbs.classificacao ?? ""} onChange={(e) => s.setR({ ibscbs: { ...r.ibscbs, classificacao: e.target.value } })} aria-label="Classificação tributária" />
                </Field>
                {blocoIBS("cbs", "Configurações do CBS")}
                {blocoIBS("ibs_estadual", "Configurações do IBS estadual")}
                {blocoIBS("ibs_municipal", "Configurações do IBS municipal")}
              </div>
            )}
            {s.aba === "estados" && (
              r.ufs.length === 0 ? (
                <p className="f15b-mudo">Esta regra vale para qualquer estado de destino que não tenha regra própria.</p>
              ) : (
                <div className="f15b-grupo">
                  <div className="f15b-ufs">
                    {UFS.map((u) => (
                      <label key={u}>
                        <input type="checkbox" checked={r.ufs.includes(u)} onChange={(e) => s.setR({ ufs: e.target.checked ? [...r.ufs, u] : r.ufs.filter((x) => x !== u) })} />
                        {u}
                      </label>
                    ))}
                  </div>
                  {s.erros[`regras[${s.sel}].ufs`] && <small className="err">{s.erros[`regras[${s.sel}].ufs`]}</small>}
                </div>
              )
            )}
          </fieldset>
        )}
      </Folha>
      {fechar.node}
      {s.node}
    </div>
  );
}

function RegrasNCMCelular() {
  const s = useRegrasNCMAux(true);
  const fechar = useFecharComPergunta(s.sujo, s.fechar);
  const itens = s.lista.data?.items ?? [];
  const semRede = !s.lista.data && (s.lista.isPaused || (s.lista.isError && ehErroDeRede(s.lista.error)));

  return (
    <div className="f15b-grupo">
      {s.recursos.data && !s.recursos.data.regras_ncm && (
        <div className="f15b-aviso" role="status">
          As regras por NCM estão desativadas: podem ser cadastradas, mas não são aplicadas às notas. Ative-as em Configurações.
        </div>
      )}
      <ErroApoio consultas={[[s.recursos, "os recursos da NF-e"]]} />
      <BuscaCelular valor={s.q} aoMudar={s.setQ} rotulo="Buscar regra por NCM" />
      {s.can("fiscal.auxiliares.criar") && (
        <div className="f15b-acoes">
          <Button type="button" className="cel-bt primary" onClick={() => s.abrir()}>
            <Plus className="ic" />
            Nova regra por NCM
          </Button>
        </div>
      )}
      {semRede ? (
        <EstadoSemConexao15B detalhe="As regras por NCM exigem conexão." aoTentar={() => void s.lista.refetch()} />
      ) : (
        <>
          {!s.lista.isLoading && <TotalDaLista rotulo="Registros" valor={contagem(s.lista.data?.total ?? itens.length, "regra", "regras")} />}
          <ListaCelular<RegraNCMItem>
            consulta={s.lista}
            paginacao={s.lista}
            rotulo="Regras por NCM"
            itens={itens}
            chave={(r) => r.id}
            oque="as regras por NCM"
            vazio={<Empty title="Nenhuma regra por NCM" text="Cadastre a regra de um NCM para não repeti-la em cada produto." />}
            linha={(r) => (
              <li key={r.id} className="cel-linha" data-testid="linha-regra-ncm">
                <button type="button" className="cel-linha-alvo" aria-haspopup="dialog" onClick={s.can("fiscal.auxiliares.editar") ? () => s.abrir(r) : undefined}>
                  <span className="cel-linha-texto">
                    <span className="cel-linha-titulo f15b-mono">{formatarNCM(r.ncm)}</span>
                    <span className="cel-linha-sec">{[...new Set(r.regras.map((x) => x.grupo_tributacao))].join(", ")}</span>
                  </span>
                  <span className="cel-linha-fim">
                    <span className="cel-linha-valor">{contagem(r.produtos, "produto", "produtos")}</span>
                  </span>
                </button>
                {s.can("fiscal.auxiliares.excluir") && (
                  <button type="button" className="cel-topo-bt" aria-label={`Excluir regra do NCM ${formatarNCM(r.ncm)}`} onClick={() => void s.excluir(r)}>
                    <Trash aria-hidden="true" />
                  </button>
                )}
              </li>
            )}
          />
        </>
      )}

      <Folha
        aberta={!!s.edit}
        titulo={s.edit?.id ? "Editar regra por NCM" : "Nova regra por NCM"}
        onFechar={() => void fechar.pedir()}
        rodape={
          <>
            <Button type="button" className="cel-bt ghost alto" onClick={() => void fechar.pedir()}>Cancelar</Button>
            <Button type="button" className="cel-bt primary alto" onClick={() => void s.salvar()} carregando={s.ocupado}>
              {s.edit?.id ? "Atualizar" : "Cadastrar"}
            </Button>
          </>
        }
      >
        {s.edit && (
          <div className="f15b-folha f15b-form">
            <span ref={fechar.ref} hidden />
            <Field label="NCM" req error={s.erros.ncm} hint="8 números" como="div">
              <CampoNCM onEscolher={(ncm) => s.setEdit({ ...s.edit!, ncm })}>
                <Input className="mono" inputMode="numeric" maxLength={8} value={s.edit.ncm} onChange={(e) => s.setEdit({ ...s.edit!, ncm: digits(e.target.value).slice(0, 8) })} aria-label="NCM da regra" />
              </CampoNCM>
            </Field>
            {s.erros.regras && <p className="err">{s.erros.regras}</p>}
            <RegrasFiscais nome="Regras fiscais do NCM" regras={s.edit.regras} onChange={(regras) => s.setEdit({ ...s.edit!, regras })} erros={errosDoEditorNCM(s.erros)} />
          </div>
        )}
      </Folha>
      {fechar.node}
      {s.node}
    </div>
  );
}

function IntermediadoresCelular() {
  const s = useIntermediadoresAux(true);
  const fechar = useFecharComPergunta(s.sujo, s.fechar);
  const itens = s.lista.data?.items ?? [];
  const semRede = !s.lista.data && (s.lista.isPaused || (s.lista.isError && ehErroDeRede(s.lista.error)));

  return (
    <div className="f15b-grupo">
      <BuscaCelular valor={s.q} aoMudar={s.setQ} rotulo="Buscar intermediador" />
      {s.can("fiscal.auxiliares.criar") && (
        <div className="f15b-acoes">
          <Button type="button" className="cel-bt primary" onClick={() => s.abrir()} data-testid="novo-intermediador">
            <Plus className="ic" />
            Novo intermediador
          </Button>
        </div>
      )}
      {semRede ? (
        <EstadoSemConexao15B detalhe="Os intermediadores exigem conexão." aoTentar={() => void s.lista.refetch()} />
      ) : (
        <>
          {!s.lista.isLoading && <TotalDaLista rotulo="Registros" valor={contagem(s.lista.data?.total ?? itens.length, "intermediador", "intermediadores")} />}
          <ListaCelular<Intermediador>
            consulta={s.lista}
            paginacao={s.lista}
            rotulo="Intermediadores"
            itens={itens}
            chave={(i) => i.id}
            oque="os intermediadores"
            vazio={<Empty title="Nenhum intermediador" text="Cadastre o marketplace pelo qual a empresa vende para informá-lo na nota." />}
            linha={(i) => (
              <li key={i.id} className="cel-linha" data-testid="linha-intermediador">
                <button type="button" className="cel-linha-alvo" aria-haspopup="dialog" onClick={s.can("fiscal.auxiliares.editar") ? () => s.abrir(i) : undefined}>
                  <span className="cel-linha-texto">
                    <span className="cel-linha-titulo">{i.nome}</span>
                    <span className="cel-linha-sec">{`${formatDoc(i.cnpj)} · ${i.id_cad_int_tran}`}</span>
                  </span>
                  <span className="cel-linha-fim">
                    <span className="cel-linha-valor">{contagem(i.em_notas, "nota", "notas")}</span>
                  </span>
                </button>
                {s.can("fiscal.auxiliares.excluir") && (
                  <button type="button" className="cel-topo-bt" aria-label={`Excluir ${i.nome}`} onClick={() => void s.excluir(i)}>
                    <Trash aria-hidden="true" />
                  </button>
                )}
              </li>
            )}
          />
        </>
      )}

      <Folha
        aberta={!!s.edit}
        titulo={s.edit?.id ? "Editar intermediador" : "Novo intermediador"}
        onFechar={() => void fechar.pedir()}
        rodape={
          <>
            <Button type="button" className="cel-bt ghost alto" onClick={() => void fechar.pedir()}>Cancelar</Button>
            <Button type="button" className="cel-bt primary alto" onClick={() => void s.salvar()} carregando={s.ocupado} data-testid="salvar-intermediador">
              {s.edit?.id ? "Atualizar" : "Cadastrar"}
            </Button>
          </>
        }
      >
        {s.edit && (
          <div className="f15b-folha f15b-form">
            <span ref={fechar.ref} hidden />
            <Field label="Nome" req error={s.erros.nome}>
              <Input value={s.edit.nome} onChange={(e) => s.setEdit({ ...s.edit!, nome: e.target.value })} placeholder="Ex.: Mercado Livre" aria-label="Nome do intermediador" />
            </Field>
            <Field como="div" label="CNPJ do intermediador" req error={s.erros.cnpj}>
              <Input className="num" value={s.edit.cnpj} onChange={(e) => { s.setEdit({ ...s.edit!, cnpj: maskCNPJ(e.target.value) }); s.consulta.digitou(e.target.value); }} inputMode="text" aria-label="CNPJ do intermediador" />
              <CnpjStatus estado={s.consulta.estado(s.edit.cnpj)} onBuscarDeNovo={() => s.consulta.consultar(s.edit!.cnpj)} />
            </Field>
            <Field label="Identificador no intermediador" req hint="Código da conta ou loja no marketplace (idCadIntTran)" error={s.erros.id_cad_int_tran}>
              <Input value={s.edit.id_cad_int_tran} maxLength={60} onChange={(e) => s.setEdit({ ...s.edit!, id_cad_int_tran: e.target.value })} aria-label="Identificador no intermediador" />
            </Field>
            <Field label="Canal de venda" hint="Opcional" error={s.erros.canal}>
              <Input value={s.edit.canal ?? ""} maxLength={40} onChange={(e) => s.setEdit({ ...s.edit!, canal: e.target.value })} aria-label="Canal de venda" />
            </Field>
          </div>
        )}
      </Folha>
      {fechar.node}
      {s.node}
    </div>
  );
}

function CertificadoCelular() {
  const s = useCertificadoAux({}, true);
  if (!s.can("fiscal.certificado.ver")) return <Empty title="Sem permissão" text="Solicite ao administrador a permissão de ver o certificado digital." />;
  if (s.cfg.isLoading) return <Spinner />;
  if (estadoDaLista(s.cfg, false) === "erro") return <ErroCarregar q={s.cfg} oque="o certificado digital" />;
  const c = s.cfg.data?.certificado;

  return (
    <div className="f15b-grupo">
      <section className="cel-cartao f15b-cartao">
        <h2>Certificado digital A1</h2>
        <p className="f15b-mudo">O certificado assina as notas fiscais e é armazenado criptografado (AES-GCM); o arquivo e a senha nunca são exibidos nem mantidos na tela.</p>
        <div className="f15b-par" role="radiogroup" aria-label="Tipo de certificado" {...radiosTeclado()}>
          <div className="f15b-item">
            <div className="f15b-item-topo">
              <b>Certificado A1</b>
              <ShieldCheck className="ic" aria-hidden="true" />
            </div>
            <small>Arquivo .pfx ou .p12 (recomendado).</small>
          </div>
        </div>
      </section>

      {c && (
        <section className="cel-cartao f15b-cartao">
          <div className="f15b-item-topo">
            <h2>Situação do certificado</h2>
            <span className={`selo ${c.situacao}`} data-testid="situacao-certificado">
              {rotuloSituacaoCertificado(c.situacao)}
            </span>
          </div>
          <dl className="f15b-dl">
            <div><dt>Validade</dt><dd className="f15b-data">{dataHoraBR(c.valido_ate).slice(0, 10)} ({c.dias_para_vencer} dias)</dd></div>
            <div><dt>Titular</dt><dd>{c.titular}</dd></div>
            <div><dt>Documento</dt><dd>{formatDoc(c.documento) || "—"}</dd></div>
            <div><dt>Impressão digital (SHA-1)</dt><dd className="f15b-mono">{c.impressao}</dd></div>
            <div><dt>Enviado por</dt><dd>{c.enviado_por || "—"} em {dataHoraBR(c.enviado_em)}</dd></div>
          </dl>
          {s.can("fiscal.certificado.editar") && (
            <div className="f15b-acoes">
              <Button type="button" className="cel-bt danger" onClick={() => void s.remover()} carregando={s.removendo} data-testid="remover-certificado">
                <Trash className="ic" />
                Remover certificado
              </Button>
            </div>
          )}
        </section>
      )}

      {s.can("fiscal.certificado.editar") && (
        <section className="cel-cartao f15b-cartao">
          <h2>{c ? "Substituir o certificado" : "Enviar o certificado"}</h2>
          <p className="f15b-mudo">Selecione o arquivo (.pfx ou .p12) e informe a senha. A raiz do CNPJ deve ser a mesma desta loja.</p>
          <div className="f15b-form">
            <Field label="Arquivo do certificado (.pfx ou .p12)">
              <input type="file" accept=".pfx,.p12" onChange={(e) => s.setArquivo(e.target.files?.[0] ?? null)} aria-label="Arquivo do certificado" data-testid="arquivo-certificado" />
            </Field>
            {s.arquivo && <p className="f15b-mudo" data-testid="certificado-escolhido">Arquivo selecionado: {s.arquivo.name}</p>}
            <Field label="Senha do certificado">
              <SenhaInput autoComplete="new-password" value={s.senha} onChange={(e) => s.setSenha(e.target.value)} aria-label="Senha do certificado" data-testid="senha-certificado" />
            </Field>
            {s.erro && <div className="f15b-erro" role="alert" data-testid="erro-certificado">{s.erro}</div>}
            <div className="f15b-acoes">
              <Button type="button" className="cel-bt primary" onClick={() => void s.enviar()} disabled={!s.arquivo} carregando={s.enviando} data-testid="enviar-certificado">
                <UploadSimple className="ic" />
                {s.enviando ? "Enviando…" : "Enviar certificado"}
              </Button>
            </div>
          </div>
        </section>
      )}

      <div className="f15b-aux-wrap">
        <Suspense fallback={<Spinner />}><Homologacao /></Suspense>
      </div>
      {s.node}
    </div>
  );
}

export default function AuxiliaresCelular() {
  const { aba, setAba, emEtapas, irEtapas } = useAbaFiscalAux();

  return (
    <div className="f15b">
      <Tela
        nome="fiscal-auxiliares"
        topo={<Topo titulo="Impostos e certificado" />}
      >
        {!emEtapas && (
          <Tabs
            className="cel-partes f15b-abas"
            value={aba}
            onChange={(v) => setAba(v as typeof aba)}
            items={ABAS_AUX}
          />
        )}
        {aba === "naturezas" && <NaturezasCelular />}
        {aba === "tributacoes" && <TributacoesCelular />}
        {aba === "regras-ncm" && <RegrasNCMCelular />}
        {aba === "intermediadores" && <IntermediadoresCelular />}
        {aba === "transacoes" && (
          <div className="f15b-aux-wrap">
            <Suspense fallback={<Spinner />}><TransacoesPagamento /></Suspense>
          </div>
        )}
        {aba === "configuracoes" && (
          <div className="f15b-aux-wrap">
            <Configuracoes emEtapas={emEtapas} onEtapas={() => irEtapas(true)} onCompleto={() => irEtapas(false)} onFechar={() => irEtapas(false)} />
            {!emEtapas && (
              <Suspense fallback={<Spinner />}>
                <RecursosNFe />
                <ModelosEmailNota />
              </Suspense>
            )}
          </div>
        )}
        {aba === "certificado" && <CertificadoCelular />}
      </Tela>
    </div>
  );
}
