import { msgErroLocal } from "../lib/erro";
import { useLinhasComId } from "../lib/useLinhasComId";
import { acaoDoConflito } from "../lib/versao-edicao";
import { type Schemas, ApiError } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { consultarReceita } from "../lib/consulta-cnpj";
import { useConsultaCEP } from "../lib/consulta-cep";
import { mesclarConsultaCEP, mesmaCidade } from "../lib/consulta-cep-mapa";
import { api, useCan, useMe } from "../lib/session";
import { Field, Input, Select, Spinner, useToast } from "../ui/ui";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { UFS } from "../lib/uf";
import "./empresa.css";
import { ValidadeLinks } from "./ValidadeLinks";
type Dados = Schemas["EmpresaDados"];
export function EmpresaDadosPage() {
    const me = useMe();
    const can = useCan();
    const [escolha, setEscolha] = useState("");
    const loja = escolha || me.data?.loja_atual.id || "";
    if (!can("config.empresa"))
        return <p role="alert">Sem permissão para gerenciar dados da empresa.</p>;
    return <><h1>Dados da empresa</h1><Field label="Loja"><Select value={loja} onChange={e => setEscolha(e.target.value)} options={(me.data?.lojas ?? []).map(l => ({ value: l.id, label: l.nome }))}/></Field>{loja && <Carregar key={loja} loja={loja}/>}<ValidadeLinks/></>;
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
    const cep = useConsultaCEP();
    async function consultar(tipo: "cnpj" | "cep") {
        setOcupado(true);
        try {
            if (tipo === "cnpj") {
                const r = await consultarReceita(v.cnpj);
                const { codigo_ibge, ...end } = r.endereco;
                setV(x => ({ ...x, ...end, codigo_municipio: mesmaCidade(x, end.cidade, end.uf) ? x.codigo_municipio : codigo_ibge, cnae: r.cnae || x.cnae, razao_social: r.razao_social, fantasia: r.fantasia, email: r.email, telefone: r.telefone }));
            }
            else {
                const r = await cep.buscar(v.cep);
                if (r.erro !== undefined) throw r.erro;
                if (r.dados) setV(x => mesclarConsultaCEP(x, r.dados!, { codigoAoTrocarCidade: "ibge" }));
            }
        }
        catch (e) {
            toast(msgErroLocal(e, "Consulta indisponível."), "erro");
        }
        finally {
            setOcupado(false);
        }
    }
    async function salvar(e: React.FormEvent) { e.preventDefault(); setOcupado(true); setErros({}); try {
        const { atualizado_em, ...campos } = v;
        const r = await api.call(api.client.PUT("/lojas/{id}/empresa", { params: { path: { id: loja } }, body: { ...campos, versao: atualizado_em } }));
        setV(r);
        setSalvo(r);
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
    return <form className="empresa-form" onSubmit={salvar}><fieldset disabled={ocupado}><section><h2>Informe os dados da empresa</h2><div className="empresa-grid">
 <Field label="Tipo" error={erros.tipo_pessoa}><Select value={v.tipo_pessoa} onChange={e => set("tipo_pessoa", e.target.value)} options={[{ value: "PJ", label: "Pessoa jurídica" }]}/></Field>
 {campo("cnpj", "CNPJ")}<button type="button" className="btn" disabled={v.tipo_pessoa !== "PJ"} onClick={() => consultar("cnpj")}>Consultar CNPJ</button>
 {campo("fantasia", "Nome fantasia")}{campo("razao_social", "Razão social")}{campo("ie", "Inscrição estadual")}
 <label className="empresa-isenta"><input type="checkbox" checked={v.ie === "ISENTO"} onChange={e => set("ie", e.target.checked ? "ISENTO" : "")}/> Isenta</label>
 {campo("im", "Inscrição municipal")}{campo("cnae", "CNAE principal")}
 <Field label="Regime tributário"><Select value={v.crt} onChange={e => set("crt", Number(e.target.value))} options={[{ value: "1", label: "Simples Nacional" }, { value: "2", label: "Simples - excesso de sublimite" }, { value: "3", label: "Regime normal" }]}/></Field>
 <Field label="Regime especial de tributação"><Select value={v.regime_especial} onChange={e => set("regime_especial", Number(e.target.value))} options={["Sem regime", "Cooperativa", "Estimativa", "Microempresa municipal", "Notário ou registrador", "Autônomo", "Sociedade de profissionais", "", "", "Outros"].flatMap((label, i) => label ? [{ value: String(i), label }] : [])}/></Field>
 </div></section><section><h2>Inscrições estaduais de substituto tributário</h2><p>Dados cadastrais por UF.</p>{erros.inscricoes_st && <p role="alert">{erros.inscricoes_st}</p>}
 {v.inscricoes_st.map((st, i) => <div className="empresa-grid" key={idsSt.chave(i)}><Field label="UF da inscrição"><Select value={st.uf} options={UFS.filter(u => u !== "EX").map(u => ({ value: u, label: u }))} onChange={e => setV(x => ({ ...x, inscricoes_st: x.inscricoes_st.map((a, j) => j === i ? { ...a, uf: e.target.value } : a) }))}/></Field><Field label="Número da inscrição"><Input value={st.inscricao} onChange={e => setV(x => ({ ...x, inscricoes_st: x.inscricoes_st.map((a, j) => j === i ? { ...a, inscricao: e.target.value } : a) }))}/></Field><button type="button" className="btn" onClick={() => { const resto = idsSt.remover(v.inscricoes_st, i); setV(x => ({ ...x, inscricoes_st: resto })); }}>Remover inscrição {i + 1}</button></div>)}
 <button type="button" className="btn" onClick={() => setV(x => ({ ...x, inscricoes_st: [...x.inscricoes_st, { uf: "BA", inscricao: "" }] }))}>Adicionar inscrição</button></section>
 <section><h2>Registre os contatos</h2><div className="empresa-grid">{campo("email", "E-mail", "email")}{campo("telefone", "Telefone")}{campo("celular", "Celular")}{campo("site", "Site")}</div></section>
 <section><h2>Cadastre o endereço</h2><div className="empresa-grid">{campo("cep", "CEP")}<button type="button" className="btn" onClick={() => consultar("cep")}>Consultar CEP</button>{campo("logradouro", "Logradouro")}{campo("numero", "Número")}{campo("complemento", "Complemento")}{campo("bairro", "Bairro")}{campo("cidade", "Cidade")}<Field label="UF"><Select value={v.uf} placeholder="Selecione" options={UFS.filter(u => u !== "EX").map(u => ({ value: u, label: u }))} onChange={e => set("uf", e.target.value)}/></Field>{campo("codigo_municipio", "Código IBGE do município")}</div></section>
 <div className="empresa-acoes"><button type="button" className="btn" onClick={() => { setV(salvo); setErros({}); }}>Cancelar</button><button className="btn primary" type="submit">{ocupado ? "Aguarde..." : "Atualizar"}</button></div></fieldset></form>;
}
