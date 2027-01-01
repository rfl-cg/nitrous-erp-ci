import { msgErroLocal } from "../lib/erro";
import { digits } from "../lib/format";
import { useLinhasComId } from "../lib/useLinhasComId";
import { acaoDoConflito } from "../lib/versao-edicao";
import { type Schemas, ApiError } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef, useState } from "react";
import { mensagemErroCNPJ, normalizarReceita, useCnpjAuto, type EmpresaReceita } from "../lib/consulta-cnpj";
import { useCepAuto } from "../lib/consulta-cep";
import { comCodigoDaCidade, mesclarConsultaCEP } from "../lib/consulta-cep-mapa";
import { BLOCO_ENDERECO, mesmoTexto } from "../lib/auto-consulta";
import { useEscritor } from "../lib/useEscritor";
import { CnpjStatus } from "../ui/CnpjStatus";
import { api, useCan, useLojaDoFormulario, useMe } from "../lib/session";
import { Field, Input, Select, Spinner, useToast } from "../ui/ui";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { UFS } from "../lib/uf";
import "./empresa.css";
import { ValidadeLinks } from "./ValidadeLinks";
import { TituloDaSecao } from "./configCabeca";
import { SemSalvarNoCelular } from "./secoesNoCelular";
type Dados = Schemas["EmpresaDados"];
export function EmpresaDadosPage() {
    const me = useMe();
    const can = useCan();
    const [escolha, setEscolha] = useState("");
    const loja = useLojaDoFormulario(escolha);
    if (!can("config.empresa"))
        return <p role="alert">Sem permissão para gerenciar dados da empresa.</p>;
    return <><TituloDaSecao titulo="Dados da empresa" mesa={<h1>Dados da empresa</h1>}/><Field label="Loja"><Select value={loja} onChange={e => setEscolha(e.target.value)} options={(me.data?.lojas ?? []).map(l => ({ value: l.id, label: l.nome }))}/></Field>{loja && <Carregar key={loja} loja={loja}/>}<ValidadeLinks/></>;
}
function Carregar({ loja }: {
    loja: string;
}) {
    const q = useQuery({ queryKey: ["empresa", loja], queryFn: () => api.call(api.client.GET("/lojas/{id}/empresa", { params: { path: { id: loja } } })) });
    if (q.isPending)
        return <Spinner />;
    if (estadoDaLista(q, false) === "erro")
        return <ErroCarregar q={q} oque="os dados da empresa"/>;
    return q.data && <><AvisoAtualizar q={q}/><Formulario loja={loja} inicial={q.data}/></>;
}
function Formulario({ loja, inicial }: {
    loja: string;
    inicial: Dados;
}) {
    const [v, setV] = useState(inicial);
    const idsSt = useLinhasComId();
    const [salvo, setSalvo] = useState(inicial);
    const [erros, setErros] = useState<Record<string, string>>({});
    const [ocupado, setOcupado] = useState(false);
    const toast = useToast();
    const qc = useQueryClient();
    const set = (k: keyof Dados, x: string | number) => setV(a => ({ ...a, [k]: x }));
    const campo = (k: keyof Dados, label: string, tipo = "text") => <Field key={k} label={label} error={erros[k]}><Input type={tipo} value={String(v[k] ?? "")} onChange={e => set(k, e.target.value)}/></Field>;
    // CNPJ e CEP se consultam sozinhos (CNPJ-62): só o vazio e o que veio da consulta anterior. «Consultar» também atualiza o que está como foi salvo
    const vRef = useRef(v);
    vRef.current = v;
    const escritor = useEscritor<Dados>(vRef, (m) => setV(x => ({ ...x, ...m })));
    const comCidade = (codigoIBGE: string) => (m: Record<string, unknown>) => comCodigoDaCidade(vRef.current, m as Partial<Dados>, codigoIBGE) as Record<string, unknown>;
    const noBotao = useRef<"cnpj" | "cep" | "">("");
    const [mantido, setMantido] = useState("");
    function aplicarReceita(receita: EmpresaReceita, atualizarSalvo: boolean) {
        const r = normalizarReceita(receita);
        const { codigo_ibge, ...end } = r.endereco;
        const novo: Record<string, unknown> = { ...end, cnae: r.cnae, razao_social: r.razao_social, fantasia: r.fantasia, email: r.email, telefone: r.telefone };
        const salvos = atualizarSalvo ? Object.fromEntries(Object.keys(novo).filter(k => novo[k]).map(k => [k, salvo[k as keyof Dados]])) : {};
        escritor.preencher(novo, [BLOCO_ENDERECO], comCidade(codigo_ibge), salvos);
        setMantido(atualizarSalvo || mesmoTexto(vRef.current.razao_social, r.razao_social) ? "" : "Para alterar, toque em «Consultar CNPJ».");
    }
    const consultaCnpj = useCnpjAuto({
        conhecido: salvo.cnpj,
        aoAchar: r => {
            aplicarReceita(r, noBotao.current === "cnpj");
            noBotao.current = "";
        },
        aoFalhar: e => {
            if (noBotao.current === "cnpj") toast(mensagemErroCNPJ(e), "erro");
            noBotao.current = "";
        },
        // o que a consulta trocou volta a ser o que está salvo
        aoSair: () => escritor.desfazer("documento", salvo as unknown as Record<string, unknown>),
    });
    const cep = useCepAuto({
        aoAchar: (r, lido) => {
            const pedido = noBotao.current === "cep";
            noBotao.current = "";
            if (digits(vRef.current.cep) !== lido) return;
            if (pedido) setV(x => mesclarConsultaCEP(x, r, { codigoAoTrocarCidade: "ibge" }));
            else escritor.preencherCEP(r, comCidade(r.codigo_ibge));
        },
        aoFalhar: (e, lido) => {
            if (digits(vRef.current.cep) === lido) escritor.cepFalhou(lido, salvo as unknown as Record<string, unknown>);
            if (noBotao.current === "cep") toast(msgErroLocal(e, "Consulta indisponível."), "erro");
            noBotao.current = "";
        },
        aoSair: () => escritor.desfazer("cep", salvo as unknown as Record<string, unknown>),
    });
    function esquecerConsultas() {
        escritor.esquecer();
        consultaCnpj.esquecer();
        cep.esquecer();
        setMantido("");
    }
    const estadoCnpj = consultaCnpj.estado(v.cnpj);
    function consultar(tipo: "cnpj" | "cep") {
        noBotao.current = tipo;
        if (tipo === "cnpj" ? !consultaCnpj.consultar(v.cnpj) : !cep.consultar(v.cep)) {
            noBotao.current = "";
            toast(tipo === "cnpj" ? "CNPJ inválido. Confira os dígitos." : "Informe os 8 números do CEP.", "erro");
        }
    }
    async function salvar(e: React.FormEvent) { e.preventDefault(); setOcupado(true); setErros({}); try {
        const { atualizado_em, ...campos } = v;
        const r = await api.call(api.client.PUT("/lojas/{id}/empresa", { params: { path: { id: loja } }, body: { ...campos, versao: atualizado_em } }));
        setV(r);
        setSalvo(r);
        esquecerConsultas();
        await qc.invalidateQueries();
        toast("Dados da empresa atualizados");
    }
    catch (e) {
        if (e instanceof ApiError)
            setErros(e.fields);
        toast(msgErroLocal(e, "Não foi possível salvar."), "erro", acaoDoConflito(e));
    }
    finally {
        setOcupado(false);
    } }
    return <><SemSalvarNoCelular sujo={JSON.stringify(v) !== JSON.stringify(salvo)}/><form className="empresa-form" onSubmit={salvar}><fieldset disabled={ocupado}><section><h2>Informe os dados da empresa</h2><div className="empresa-grid">
 <Field label="Tipo" error={erros.tipo_pessoa}><Select value={v.tipo_pessoa} onChange={e => set("tipo_pessoa", e.target.value)} options={[{ value: "PJ", label: "Pessoa jurídica" }]}/></Field>
 <Field como="div" label="CNPJ" error={erros.cnpj}><Input aria-label="CNPJ" autoCapitalize="characters" value={v.cnpj} onChange={e => { set("cnpj", e.target.value); if (v.tipo_pessoa === "PJ") consultaCnpj.digitou(e.target.value); }} onKeyDown={e => { if (e.key === "Enter" && v.tipo_pessoa === "PJ") { e.preventDefault(); consultar("cnpj"); } }}/></Field><button type="button" className="btn" disabled={v.tipo_pessoa !== "PJ" || estadoCnpj.fase === "buscando"} onClick={() => consultar("cnpj")}>Consultar CNPJ</button>
 <CnpjStatus estado={estadoCnpj} mantido={mantido} onBuscarDeNovo={() => consultar("cnpj")} dica="O nome e o endereço são preenchidos automaticamente pelo CNPJ."/>
 {campo("fantasia", "Nome fantasia")}{campo("razao_social", "Razão social")}{campo("ie", "Inscrição estadual")}
 <label className="empresa-isenta"><input type="checkbox" checked={v.ie === "ISENTO"} onChange={e => set("ie", e.target.checked ? "ISENTO" : "")}/> Isenta</label>
 {campo("im", "Inscrição municipal")}{campo("cnae", "CNAE principal")}
 <Field label="Regime tributário"><Select value={v.crt} onChange={e => set("crt", Number(e.target.value))} options={[{ value: "1", label: "Simples Nacional" }, { value: "2", label: "Simples - excesso de sublimite" }, { value: "3", label: "Regime normal" }]}/></Field>
 <Field label="Regime especial de tributação"><Select value={v.regime_especial} onChange={e => set("regime_especial", Number(e.target.value))} options={["Sem regime", "Cooperativa", "Estimativa", "Microempresa municipal", "Notário ou registrador", "Autônomo", "Sociedade de profissionais", "", "", "Outros"].flatMap((label, i) => label ? [{ value: String(i), label }] : [])}/></Field>
 </div></section><section><h2>Inscrições estaduais de substituto tributário</h2><p>Dados cadastrais por UF.</p>{erros.inscricoes_st && <p role="alert">{erros.inscricoes_st}</p>}
 {v.inscricoes_st.map((st, i) => <div className="empresa-grid" key={idsSt.chave(i)}><Field label="UF da inscrição"><Select value={st.uf} options={UFS.filter(u => u !== "EX").map(u => ({ value: u, label: u }))} onChange={e => setV(x => ({ ...x, inscricoes_st: x.inscricoes_st.map((a, j) => j === i ? { ...a, uf: e.target.value } : a) }))}/></Field><Field label="Número da inscrição"><Input value={st.inscricao} onChange={e => setV(x => ({ ...x, inscricoes_st: x.inscricoes_st.map((a, j) => j === i ? { ...a, inscricao: e.target.value } : a) }))}/></Field><button type="button" className="btn" onClick={() => { const resto = idsSt.remover(v.inscricoes_st, i); setV(x => ({ ...x, inscricoes_st: resto })); }}>Remover inscrição {i + 1}</button></div>)}
 <button type="button" className="btn" onClick={() => setV(x => ({ ...x, inscricoes_st: [...x.inscricoes_st, { uf: "BA", inscricao: "" }] }))}>Adicionar inscrição</button></section>
 <section><h2>Registre os contatos</h2><div className="empresa-grid">{campo("email", "E-mail", "email")}{campo("telefone", "Telefone")}{campo("celular", "Celular")}{campo("site", "Site")}</div></section>
 <section><h2>Cadastre o endereço</h2><div className="empresa-grid"><Field label="CEP" error={erros.cep}><Input value={v.cep} inputMode="numeric" onChange={e => { set("cep", e.target.value); cep.digitou(e.target.value); }}/></Field><button type="button" className="btn" disabled={cep.estado(v.cep).fase === "buscando"} onClick={() => consultar("cep")}>Consultar CEP</button>{campo("logradouro", "Logradouro")}{campo("numero", "Número")}{campo("complemento", "Complemento")}{campo("bairro", "Bairro")}{campo("cidade", "Cidade")}<Field label="UF"><Select value={v.uf} placeholder="Selecione" options={UFS.filter(u => u !== "EX").map(u => ({ value: u, label: u }))} onChange={e => set("uf", e.target.value)}/></Field>{campo("codigo_municipio", "Código IBGE do município")}</div></section>
 <div className="empresa-acoes"><button type="button" className="btn" onClick={() => { setV(salvo); setErros({}); esquecerConsultas(); }}>Cancelar</button><button className="btn primary" type="submit">{ocupado ? "Aguarde..." : "Atualizar"}</button></div></fieldset></form></>;
}
