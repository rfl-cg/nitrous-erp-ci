import { ApiError, type Schemas } from "@nitrous/api-client";
import { msgErroLocal, msgCampos, temErrosDeCampo } from "../lib/erro";
import { Buildings, Check, EnvelopeSimple, ImageSquare, Receipt, Storefront, UserPlus } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { Assistente, useEtapas, type Etapa } from "../ui/Assistente";
import { Field, Input, Select, Spinner, useToast } from "../ui/ui";
import { ErroCarregar, ErroOpcoes, estadoDaLista } from "../ui/ErroCarregar";
import { digits, limparCNPJ, maskCEP, maskCNPJ, maskPhone, validarCNPJ } from "../lib/format";
import { gravarDadosLoja, titulo, useConsultaCNPJ } from "../lib/consulta-cnpj";
import { api, useCan, useMe } from "../lib/session";
import { RAIZ_ASSISTENTE, SELETOR_ERRO_COM_MENSAGEM, useIrParaErro } from "../lib/ir-para-erro";
import { UFS } from "../lib/uf";
import { emailValido } from "../lib/validacao";
import { Bloco } from "./cadastros/PessoaEtapas";
import "./primeiro-acesso.css";
import { radiosTeclado } from "../ui/useAbasTeclado";

type Dados = Schemas["EmpresaDados"];
type Convidado = { nome: string; email: string; grupo: string };


/**
 * Primeiro acesso (E-04): o passo a passo de boas-vindas da empresa nova. As etapas 1 e 2 gravam na mesma loja principal que
 * "Dados fiscais da loja" usa (`/lojas/{id}/empresa`), para a configuração fiscal já a encontrar preenchida. A etapa 3 usa a
 * logomarca da loja (CF-07) e a 4 convida pelo cadastro de funcionários (e-mail com link de uso único).
 */
export function PrimeiroAcesso() {
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const { data: me } = useMe();
  const can = useCan();
  const loja = me?.loja_atual.id ?? "";
  const dados = useQuery({ queryKey: ["empresa", loja], enabled: !!loja, queryFn: () => api.call(api.client.GET("/lojas/{id}/empresa", { params: { path: { id: loja } } })) });
  const grupos = useQuery({ queryKey: ["grupos"], queryFn: () => api.call(api.client.GET("/grupos-acesso")) });
  const logo = useQuery({ queryKey: ["logo", loja], enabled: !!loja, queryFn: () => api.call(api.client.GET("/lojas/{id}/logo", { params: { path: { id: loja } } })) });

  const [empresa, setEmpresa] = useState("");
  const [lojaNome, setLojaNome] = useState("");
  const [d, setD] = useState<Dados | null>(null);
  const [erros, setErros] = useState<Record<string, string>>({});
  // UX-22d: a gravação de cada etapa fica na etapa (o «Nome» existe na da empresa e na da loja, escondida): só o visível
  // conta, sem trocar de etapa. As lojas do convite marcam só a mensagem (`small.err`).
  const irParaErro = useIrParaErro(SELETOR_ERRO_COM_MENSAGEM, RAIZ_ASSISTENTE);
  const [aviso, setAviso] = useState("");
  const [enviandoLogo, setEnviandoLogo] = useState(false);
  const [convidados, setConvidados] = useState<Convidado[]>([]);
  const [conv, setConv] = useState({ nome: "", email: "", grupo: "", lojas: [] as string[] });
  const [mostrarConv, setMostrarConv] = useState(true);
  const [fiscalAgora, setFiscalAgora] = useState(false);
  const [salvando, setSalvando] = useState(false);
  const iniciou = useRef(false);

  useEffect(() => {
    if (iniciou.current || !me || !dados.data) return;
    iniciou.current = true;
    setEmpresa(me.empresa);
    setLojaNome(me.loja_atual.nome);
    setD(dados.data);
    setConv((c) => ({ ...c, lojas: me.lojas.length === 1 ? [me.lojas[0].id] : [] }));
  }, [me, dados.data]);

  const set = (k: keyof Dados, v: string) => setD((x) => (x ? { ...x, [k]: v } : x));
  const erroDe = (...ks: string[]) => ks.map((k) => erros[k]).find(Boolean);
  const falha = (e: unknown, padrao: string) => {
    if (e instanceof ApiError) {
      setErros(e.fields);
      toast(msgCampos(e), "erro");
      if (temErrosDeCampo(e)) irParaErro();
    } else toast(padrao, "erro");
    return false;
  };

  const consulta = useConsultaCNPJ();
  const consultarCNPJ = async () => {
    if (!d) return;
    setAviso("");
    setErros({});
    const r = await consulta.consultar(d);
    if (r.erro) return setErros({ cnpj: r.erro });
    if (r.aviso) setAviso(r.aviso);
    if (!r.dados || !r.empresa) return;
    setD(r.dados);
    if (lojaNome === me?.loja_atual.nome) setLojaNome(titulo(r.empresa.nome_fantasia || r.empresa.razao_social));
  };

  const consultarCEP = async () => {
    if (!d) return;
    setErros({});
    const r = await consulta.consultarCEP(d);
    if (r.erro) setErros({ cep: r.erro });
    else if (r.dados) setD(r.dados);
  };

  const gravarDados = async (campos: Partial<Dados>) => {
    const r = await gravarDadosLoja(loja, campos);
    setD(r);
    qc.setQueryData(["empresa", loja], r);
  };

  const salvarEmpresa = async () => {
    if (!d) return false;
    setErros({});
    try {
      if (empresa.trim() !== me?.empresa) await api.call(api.client.PUT("/primeiro-acesso/empresa", { body: { nome: empresa.trim() } }));
      await gravarDados({ cnpj: limparCNPJ(d.cnpj), razao_social: d.razao_social, fantasia: d.fantasia, cnae: d.cnae, email: d.email, telefone: d.telefone, cep: d.cep, logradouro: d.logradouro, numero: d.numero, complemento: d.complemento, bairro: d.bairro, cidade: d.cidade, uf: d.uf, codigo_municipio: d.codigo_municipio });
      await qc.invalidateQueries({ queryKey: ["me"] });
      return true;
    } catch (e) {
      return falha(e, "Não foi possível salvar a empresa. Tente de novo.");
    }
  };

  const salvarLoja = async () => {
    if (!d) return false;
    setErros({});
    try {
      if (lojaNome.trim() !== me?.loja_atual.nome) await api.call(api.client.PUT("/lojas/{id}", { params: { path: { id: loja } }, body: { nome: lojaNome.trim() } }));
      await gravarDados({ fantasia: d.fantasia, email: d.email, telefone: d.telefone, cep: d.cep, logradouro: d.logradouro, numero: d.numero, complemento: d.complemento, bairro: d.bairro, cidade: d.cidade, uf: d.uf, codigo_municipio: d.codigo_municipio });
      await qc.invalidateQueries({ queryKey: ["me"] });
      return true;
    } catch (e) {
      return falha(e, "Não foi possível salvar a loja. Tente de novo.");
    }
  };

  const enviarLogo = async (arq: File | undefined) => {
    if (!arq) return;
    setErros({});
    if (arq.size > 2 * 1024 * 1024) return setErros({ logo: "A imagem passa de 2 MB." });
    setEnviandoLogo(true);
    try {
      await api.upload(`/lojas/${loja}/logo`, arq, arq.name, "PUT");
      await qc.invalidateQueries({ queryKey: ["logo"] });
    } catch (e) {
      setErros({ logo: msgErroLocal(e, "Não foi possível enviar a imagem.") });
    } finally {
      setEnviandoLogo(false);
    }
  };

  const convPreenchido = !!(conv.nome.trim() || conv.email.trim());
  const enviarConvite = async () => {
    setErros({});
    const f: Record<string, string> = {};
    if (conv.nome.trim().length < 2) f.conv_nome = "Informe o nome.";
    if (!emailValido(conv.email)) f.conv_email = "Informe um e-mail válido.";
    if (!conv.grupo) f.conv_grupo = "Escolha o grupo de acesso.";
    if (!conv.lojas.length) f.conv_lojas = "Escolha pelo menos uma loja.";
    if (Object.keys(f).length) {
      setErros(f);
      irParaErro();
      return false;
    }
    try {
      await api.call(api.client.POST("/funcionarios", { body: { nome: conv.nome.trim(), email: conv.email.trim().toLowerCase(), lojas: conv.lojas, acesso: { permitir: true, grupo_id: conv.grupo, convidar: true } } }));
      setConvidados((l) => [...l, { nome: conv.nome.trim(), email: conv.email.trim().toLowerCase(), grupo: grupos.data?.find((g) => g.id === conv.grupo)?.nome ?? "" }]);
      setConv((c) => ({ nome: "", email: "", grupo: "", lojas: c.lojas.length === 1 ? c.lojas : [] }));
      setMostrarConv(false);
      return true;
    } catch (e) {
      if (e instanceof ApiError) {
        const m: Record<string, string> = {};
        for (const [k, v] of Object.entries(e.fields)) m[k === "email" ? "conv_email" : k === "nome" ? "conv_nome" : k === "lojas" ? "conv_lojas" : k.startsWith("acesso") ? "conv_grupo" : k] = v;
        setErros(m);
        if (!Object.keys(m).length) toast(e.message, "erro");
        else irParaErro();
        return false;
      }
      toast("Não foi possível enviar o convite. Tente de novo.", "erro");
      return false;
    }
  };

  const etapas: Etapa[] = [
    {
      id: "empresa", titulo: "Sua empresa", icone: <Buildings />,
      texto: "Confirme o nome da empresa e, se quiser, o CNPJ: buscamos a razão social e o endereço para você.",
      dicas: [{ icone: <Check />, texto: "O CNPJ é opcional agora; dá para informar depois em Configurações." }],
      valida: () => empresa.trim().length >= 2 || "Informe o nome da empresa.",
    },
    {
      id: "loja", titulo: "Sua loja", icone: <Storefront />,
      texto: "Esta é a sua loja principal. O endereço e o telefone ficam nos dados fiscais da loja, e as notas já os encontram preenchidos.",
      valida: () => lojaNome.trim().length >= 2 || "Informe o nome da loja.",
    },
    {
      id: "logo", titulo: "Logomarca", icone: <ImageSquare />, opcional: true, vazia: () => !logo.data?.imagem,
      texto: "Envie a logomarca da empresa. Ela aparece no topo do sistema e nos documentos da loja. PNG ou JPG, até 2 MB.",
    },
    {
      id: "usuarios", titulo: "Convidar usuários", icone: <UserPlus />, opcional: true, vazia: () => !convPreenchido && convidados.length === 0,
      texto: "Convide quem vai usar o sistema com você. A pessoa recebe um e-mail com um link para escolher a própria senha.",
      dicas: [{ icone: <EnvelopeSimple />, texto: "O link vale por 7 dias e só pode ser usado uma vez." }],
    },
    {
      id: "fiscal", titulo: "Notas fiscais", icone: <Receipt />, opcional: true, vazia: () => !fiscalAgora, rotuloPular: "Depois",
      texto: "Quer configurar a emissão de notas fiscais agora? É opcional: você pode fazer isso depois em Fiscal.",
    },
    { id: "pronto", titulo: "Pronto", icone: <Check />, texto: "Confira o resumo. Você pode reabrir este passo a passo em Configurações." },
  ];
  const et = useEtapas(etapas);
  // ONB-03: quem vem de um passo da configuração nova abre direto na etapa pedida (uma vez, depois dos dados)
  const { etapa } = useSearch({ strict: false }) as { etapa?: string };
  const pulou = useRef(false);
  useEffect(() => {
    if (pulou.current || !d || !etapa) return;
    pulou.current = true;
    et.irPara(etapa);
  });

  const encerrar = async (acao: "concluir" | "dispensar", fiscal = false) => {
    const irParaDestino = () => {
      if (fiscal) nav({ to: "/fiscal/auxiliares", search: { aba: "configuracoes" } as never });
      else nav({ to: "/" });
    };
    // reabrir o passo a passo por Configurações sem nada pendente (outro usuário, ou empresa antiga): só sai da tela
    if (!me?.primeiro_acesso) return irParaDestino();
    setSalvando(true);
    try {
      await api.call(api.client.POST("/primeiro-acesso/encerrar", { body: { acao } }));
      qc.setQueryData(["me"], (m: typeof me) => (m ? { ...m, primeiro_acesso: false } : m));
      await qc.invalidateQueries({ queryKey: ["me"] });
      irParaDestino();
    } catch (e) {
      toast(msgErroLocal(e, "Não foi possível salvar. Tente de novo."), "erro");
      setSalvando(false);
    }
  };

  const antesDeAvancar = async (de: Etapa) => {
    if (de.id === "empresa") return salvarEmpresa();
    if (de.id === "loja") return salvarLoja();
    if (de.id === "usuarios" && convPreenchido) return enviarConvite();
    return true;
  };

  if (me && !can("config.empresa")) return <p role="alert">Só quem administra a empresa abre o primeiro acesso.</p>;
  // os dados da empresa não vieram: sem isto o Spinner girava para sempre; o erro fica no lugar, na mesma tela (TD-ERRO-LISTAS-c)
  if (me && !d && estadoDaLista(dados, false) === "erro") return <ErroCarregar q={dados} oque="os dados da empresa" />;
  if (!me || !d || dados.isPending) return <Spinner />;
  const grupoSel = grupos.data?.map((g) => ({ value: g.id, label: g.nome })) ?? [];

  return (
    <Assistente
      titulo="Primeiros passos" et={et}
      descartar={{ titulo: "Fazer depois?", texto: "O que você já salvou continua. Para voltar, abra Configurações › Primeiro acesso.", rotulo: "Fazer depois" }}
      sujo={() => true}
      onFechar={() => encerrar("dispensar")}
      antesDeAvancar={antesDeAvancar}
      testidProximo="pa-proximo"
      salvar={() => encerrar("concluir", fiscalAgora)}
      salvando={salvando}
      rotuloSalvar={fiscalAgora ? "Configurar as notas" : "Ir para o início"}
      revisao={{ id: "pronto", conteudo: (
        <div data-testid="pa-resumo">
          <Bloco titulo="Empresa" etapa="empresa" onEditar={et.irPara} linhas={[["Nome", empresa], ["CNPJ", d.cnpj && maskCNPJ(d.cnpj)], ["Razão social", d.razao_social]]} />
          <Bloco titulo="Loja" etapa="loja" onEditar={et.irPara} linhas={[["Nome", lojaNome], ["Telefone", d.telefone && maskPhone(d.telefone)], ["Endereço", [d.logradouro, d.numero, d.bairro].filter(Boolean).join(", ")], ["Cidade", [d.cidade, d.uf].filter(Boolean).join(" / ")]]} />
          <Bloco titulo="Logomarca" etapa="logo" onEditar={et.irPara} linhas={[["Imagem", logo.data?.imagem ? "Enviada" : ""]]} />
          <Bloco titulo="Usuários convidados" etapa="usuarios" onEditar={et.irPara} linhas={convidados.map((c): [string, string] => [c.nome, `${c.email} (${c.grupo})`])} />
          <Bloco titulo="Notas fiscais" etapa="fiscal" onEditar={et.irPara} linhas={[["Configurar agora", fiscalAgora ? "Sim, depois de concluir" : "Depois"]]} />
        </div>
      ) }}
    >
      <div data-etapa="empresa" className="pa-bloco">
        <div className="fgrid g4">
          <Field label="Nome da empresa" req span={4} error={erroDe("nome")}>
            <Input value={empresa} onChange={(e) => setEmpresa(e.target.value)} data-autofocus data-testid="pa-empresa" autoComplete="organization" />
          </Field>
          <Field label="CNPJ" span={2} error={erroDe("cnpj")} hint="Opcional agora.">
            <Input value={maskCNPJ(d.cnpj)} onChange={(e) => set("cnpj", limparCNPJ(e.target.value))} inputMode="text" autoCapitalize="characters" data-testid="pa-cnpj" />
          </Field>
          <div className="f s2" style={{ alignSelf: "end" }}>
            <button type="button" className="btn" onClick={consultarCNPJ} disabled={consulta.buscando || !validarCNPJ(d.cnpj)} data-testid="pa-buscar-cnpj">
              {consulta.buscando && <Spinner />} Consultar CNPJ
            </button>
          </div>
          {aviso && <p className="s4" role="status" data-testid="pa-aviso-cnpj">{aviso}</p>}
          <Field label="Razão social" span={4} error={erroDe("razao_social")}>
            <Input value={d.razao_social} onChange={(e) => set("razao_social", e.target.value)} data-testid="pa-razao" />
          </Field>
        </div>
        <p className="pa-depois">
          Prefere configurar depois? <button type="button" className="asst-lnk" onClick={() => encerrar("dispensar")} data-testid="pa-depois">Fazer depois</button>
        </p>
      </div>

      <div data-etapa="loja" className="pa-bloco">
        <div className="fgrid g4">
          <Field label="Nome da loja" req span={4} error={erroDe("nome")}>
            <Input value={lojaNome} onChange={(e) => setLojaNome(e.target.value)} data-autofocus data-testid="pa-loja" />
          </Field>
          <Field label="Telefone" span={2} error={erroDe("telefone")}>
            <Input value={maskPhone(d.telefone)} onChange={(e) => set("telefone", e.target.value)} inputMode="tel" data-testid="pa-telefone" />
          </Field>
          <Field label="E-mail da loja" span={2} error={erroDe("email")}>
            <Input kind="email" type="email" value={d.email} onChange={(e) => set("email", e.target.value)} />
          </Field>
          <Field label="CEP" span={2} error={erroDe("cep")}>
            <Input value={maskCEP(d.cep)} onChange={(e) => set("cep", e.target.value)} onBlur={() => digits(d.cep).length === 8 && !d.logradouro && consultarCEP()} inputMode="numeric" data-testid="pa-cep" />
          </Field>
          <Field label="Logradouro" span={2} error={erroDe("logradouro")}>
            <Input value={d.logradouro} onChange={(e) => set("logradouro", e.target.value)} />
          </Field>
          <Field label="Número" error={erroDe("numero")}>
            <Input value={d.numero} onChange={(e) => set("numero", e.target.value)} data-testid="pa-numero" />
          </Field>
          <Field label="Complemento">
            <Input value={d.complemento} onChange={(e) => set("complemento", e.target.value)} />
          </Field>
          <Field label="Bairro" error={erroDe("bairro")}>
            <Input value={d.bairro} onChange={(e) => set("bairro", e.target.value)} />
          </Field>
          <Field label="Cidade" error={erroDe("cidade")}>
            <Input value={d.cidade} onChange={(e) => set("cidade", e.target.value)} />
          </Field>
          <Field label="UF" error={erroDe("uf", "codigo_municipio")}>
            <Select value={d.uf} placeholder="UF" options={UFS.filter((u) => u !== "EX").map((u) => ({ value: u, label: u }))} onChange={(e) => set("uf", e.target.value)} />
          </Field>
        </div>
      </div>

      <div data-etapa="logo" className="pa-bloco">
        {logo.data?.imagem ? <img className="pa-logo" src={logo.data.imagem} alt="Logomarca enviada" data-testid="pa-logo-img" /> : <p className="muted">Nenhuma logomarca enviada.</p>}
        <ErroOpcoes q={logo} oque="a logomarca" />
        <label className="btn" style={{ marginTop: 12 }}>
          {enviandoLogo && <Spinner />} {logo.data?.imagem ? "Trocar imagem" : "Escolher imagem"}
          <input type="file" accept="image/png,image/jpeg" hidden data-testid="pa-logo-arquivo" onChange={(e) => { void enviarLogo(e.target.files?.[0]); e.target.value = ""; }} />
        </label>
        {erros.logo && <p className="err" role="alert">{erros.logo}</p>}
      </div>

      <div data-etapa="usuarios" className="pa-bloco">
        {convidados.length > 0 && (
          <ul className="pa-convidados" data-testid="pa-convidados">
            {convidados.map((c) => (
              <li key={c.email}>
                <Check weight="bold" /> <span><b>{c.nome}</b> · {c.email} · {c.grupo} <small>Convite enviado</small></span>
              </li>
            ))}
          </ul>
        )}
        {mostrarConv ? (
          <div className="fgrid g4">
            <Field label="Nome" span={2} error={erroDe("conv_nome")}>
              <Input value={conv.nome} onChange={(e) => setConv({ ...conv, nome: e.target.value })} data-autofocus data-testid="pa-conv-nome" autoComplete="off" />
            </Field>
            <Field label="E-mail" span={2} error={erroDe("conv_email")}>
              <Input kind="email" type="email" value={conv.email} onChange={(e) => setConv({ ...conv, email: e.target.value })} data-testid="pa-conv-email" autoComplete="off" />
            </Field>
            <Field label="Grupo de acesso" span={2} error={erroDe("conv_grupo")} hint="Define o que a pessoa pode ver e fazer.">
              <Select value={conv.grupo} placeholder="Selecione" options={grupoSel} onChange={(e) => setConv({ ...conv, grupo: e.target.value })} data-testid="pa-conv-grupo" />
              <ErroOpcoes q={grupos} oque="os grupos de acesso" />
            </Field>
            <fieldset className="f s2 pa-lojas" data-testid="pa-conv-lojas">
              <legend>Lojas com acesso</legend>
              {me.lojas.map((l) => (
                <label key={l.id} className="ck">
                  <input type="checkbox" checked={conv.lojas.includes(l.id)} onChange={(e) => setConv({ ...conv, lojas: e.target.checked ? [...conv.lojas, l.id] : conv.lojas.filter((x) => x !== l.id) })} /> {l.nome}
                </label>
              ))}
              {erros.conv_lojas && <small className="err">{erros.conv_lojas}</small>}
            </fieldset>
            <div className="f s4">
              <button type="button" className="btn" onClick={() => void enviarConvite()} data-testid="pa-conv-enviar">
                <EnvelopeSimple className="ic" /> Enviar convite
              </button>
            </div>
          </div>
        ) : (
          <button type="button" className="btn" onClick={() => setMostrarConv(true)} data-testid="pa-conv-outro">
            <UserPlus className="ic" /> Adicionar outro
          </button>
        )}
      </div>

      <div data-etapa="fiscal" className="pa-bloco">
        <div className="type-pick" role="radiogroup" aria-label="Notas fiscais" {...radiosTeclado()}>
          <button type="button" role="radio" aria-checked={fiscalAgora} className={fiscalAgora ? "on" : ""} onClick={() => setFiscalAgora(true)} data-testid="pa-fiscal-agora">
            <b>Configurar agora</b>
            <small>Abre a configuração fiscal da loja ao terminar.</small>
          </button>
          <button type="button" role="radio" aria-checked={!fiscalAgora} className={!fiscalAgora ? "on" : ""} onClick={() => setFiscalAgora(false)} data-testid="pa-fiscal-depois">
            <b>Depois</b>
            <small>Você configura em Fiscal quando precisar emitir notas.</small>
          </button>
        </div>
      </div>
    </Assistente>
  );
}
