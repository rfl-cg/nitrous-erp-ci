import { useLinhasComId } from "../../lib/useLinhasComId";
import { acaoConflitoDeEdicao } from "../../lib/versao-edicao";
import { msgFixa, msgCampos, ehSemPermissao } from "../../lib/erro";
import { ArmazemIndisponivel } from "../../lib/offline/armazem-erro";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { ArrowLeft, Buildings, Globe, ListChecks, LockSimpleOpen, MagnifyingGlass, Plus, Trash, User, Warning } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useRef, useState, type ReactNode } from "react";
import { useSaidaSegura } from "../../lib/saida-segura";
import { useVoltarOu } from "../../lib/voltar";
import { useModoUI } from "../../shell/modo-ui";
import { RAIZ_ASSISTENTE, useIrParaErro } from "../../lib/ir-para-erro";
import { useRealce } from "../../lib/realce";
import { mensagemErroCNPJ, normalizarReceita, tituloNome, useCnpjAuto, type EmpresaReceita } from "../../lib/consulta-cnpj";
import { useCepAuto } from "../../lib/consulta-cep";
import { BLOCO_ENDERECO, criarEscritor, mesmoTexto, type Escritor } from "../../lib/auto-consulta";
import { CnpjStatus } from "../../ui/CnpjStatus";
import { capitalizar } from "../../lib/datas";
import { cpfComLetra, cpfDigitado, digits, documentoAoTrocarTipo, limparCNPJ, maskCEP, maskCNPJ, maskCPF, maskPhone } from "../../lib/format";
import { enderecoPrincipal } from "../../lib/pessoa";
import { useUrlLocal } from "../../lib/imagem";
import { api, useMe } from "../../lib/session";
import { Assistente, useEtapas } from "../../ui/Assistente";
import { CidadeInput } from "../../ui/CidadeInput";
import { FotoArquivos } from "../../ui/FotoArquivos";
import { Field, Input, Num, Select, Spinner, Switch, useToast } from "../../ui/ui";
import { EntradaNumeroExtra } from "./FiltroCampoExtra";
import { CampoProtegido, LinhaProtegida, mascarado, oculto, OCULTO, restrito, type Classe } from "../../ui/Protegido";
import { detalheNaoEncontrado, ErroCarregar, erroDoDetalhe, ErroOpcoes, NaoEncontrado, opcoesFalharam } from "../../ui/ErroCarregar";
import { ErroCondicoes, useCondicoes } from "../financeiro/condicoes";
import { PAPEIS, ROTAS_EM_ETAPAS, UFS, type TipoPessoaRota } from "./comum";
import { DocumentoEscolhido, documentoValido, EtapaDocumento, RevisaoPessoa, etapasPessoa, useDuplicidade } from "./PessoaEtapas";
import { ConsultaCadastroSEFAZ } from "./ConsultaCadastroSEFAZ";
import { EtiquetasCliente } from "../marketing/Etiquetas";
import { Consentimento } from "../marketing/Consentimento";
import { MatrizCampo, RedeAviso } from "./RedeCredito";
import { linkSecao } from "../../lib/secao";
import { useSecaoVisivel } from "../../lib/secao-visivel";
import { useFuncionariosOpcoes } from "../../lib/listas-apoio";
import { OQUE } from "../../lib/nomes-apoio";
import { useAtalhoSalvar } from "../../lib/atalhos";
import { radiosTeclado } from "../../ui/useAbasTeclado";
import { SelectBusca } from "../../ui/SelectBusca";

const FormCelular = lazy(() => import("./PessoaFormCelular"));

export type Form = Schemas["PessoaEdicao"] & { enderecos: Schemas["Endereco"][]; contatos: Schemas["Contato"][] };

const novoEndereco = (principal = false): Schemas["Endereco"] => ({ principal, cep: "", logradouro: "", numero: "", complemento: "", bairro: "", cidade: "", uf: "" });
const vazio = (): Form => ({ tipo_pessoa: "PJ", ativo: true, nome: "", enderecos: [novoEndereco(true)], contatos: [], campos_extras: {} });

/** Do que a consulta traz, o que fica no cadastro (o resto é do primeiro endereço). */
const TOPO = ["razao_social", "nome", "email", "telefone"];
const doEnderecoNaConsulta = (e: Schemas["Endereco"]) => ({ cep: e.cep, logradouro: e.logradouro, numero: e.numero, complemento: e.complemento, bairro: e.bairro, cidade: e.cidade, uf: e.uf, codigo_ibge: e.codigo_ibge });

/** Uso dentro de outra tela (ex.: pedido em campo): só o passo a passo, sem navegar; ao salvar devolve a pessoa e a tela de origem segue de onde parou. */
export type PessoaEmbutida = {
  inicial?: Partial<Form>;
  aoSalvar: (p: Schemas["Pessoa"]) => void;
  aoFechar: () => void;
  /** Sem sinal (Modo vendedor, VC-08): guarda o cadastro no aparelho em vez de chamar a API; devolve a pessoa provisória. Foto e anexos não vão. */
  salvar?: (body: Schemas["PessoaInput"]) => Promise<Schemas["Pessoa"]>;
  /** Texto do aviso depois de salvar (padrão: «Cliente cadastrado»). */
  aviso?: string;
  /** Texto da pergunta ao fechar o passo a passo (padrão: o de cadastro novo), para quem abre sobre algo que já existe. */
  descartar?: { titulo: string; texto: string; rotulo: string };
  /** O documento que já existe no sistema não para o passo a passo: quem chama trata a repetição depois de salvar (correção na fila). */
  documentoRepetidoSegue?: boolean;
};

export function PessoaForm({ rota, id, embutido }: { rota: TipoPessoaRota; id?: string; embutido?: PessoaEmbutida }) {
  const idsEnderecos = useLinhasComId();
  const idsContatos = useLinhasComId();
  const cfg = PAPEIS[rota];
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const { data: me } = useMe();
  const vendedores = useFuncionariosOpcoes();
  const tiposEnd = useQuery({ queryKey: ["tipos-endereco"], queryFn: () => api.call(api.client.GET("/tipos-endereco")) });
  const tiposCont = useQuery({ queryKey: ["tipos-contato"], queryFn: () => api.call(api.client.GET("/tipos-contato")) });
  const condicoes = useCondicoes();
  const extras = useQuery({ queryKey: ["campos-extras", cfg.papel], queryFn: () => api.call(api.client.GET("/campos-extras", { params: { query: { entidade: cfg.papel } } })) });
  const existente = useQuery({ queryKey: [rota, "item", id], enabled: !!id, queryFn: () => api.call(api.client.GET(`/${rota}/{id}` as "/clientes/{id}", { params: { path: { id: id! } } })) });

  const [f, setF] = useState<Form>(() => ({ ...vazio(), ...embutido?.inicial }));
  const [formCarregado, setFormCarregado] = useState<Form>();
  const [vendedorEditado, setVendedorEditado] = useState(false);
  const [matrizNome, setMatrizNome] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  const [preenchidos, setPreenchidos] = useRealce<Set<string>>(new Set(), 1000);
  const [pendentes, setPendentes] = useState<File[]>([]);
  const [foto, setFoto] = useState<File | null>(null);
  const fotoPrevia = useUrlLocal(foto);
  const novoRef = useRef(false);
  const [rodada, setRodada] = useState(0); // «Salvar e novo» no celular recomeça pela primeira etapa
  // Novo cadastro abre em etapas; ?completo=1 (ou editar) mostra o formulário completo. O estado (`f`) é o mesmo nos dois modos.
  const { completo: completoQ } = useSearch({ strict: false }) as { completo?: unknown };
  const emEtapas = !id && ROTAS_EM_ETAPAS.includes(rota) && (!!embutido || String(completoQ ?? "") !== "1");
  const [semDoc, setSemDoc] = useState(false);
  const [alfa, setAlfa] = useState(false);
  const { duplicado, consultando, conferencia } = useDuplicidade(rota, f.documento, !id);
  const celular = useModoUI() === "celular";
  // CEL-04: no celular o cadastro usa os moldes do celular; o cadastro rápido embutido continua no assistente
  const noCelular = celular && !embutido;
  const irAoErroCelular = useRef<(campo: Element | null, documento: boolean) => boolean>(undefined);
  const irParaErro = useIrParaErro(".has-error, .crow .invalid", emEtapas && !noCelular ? RAIZ_ASSISTENTE : undefined);
  const et = useEtapas(etapasPessoa({ rota, papel: cfg, f, semDoc, duplicado: !!duplicado && !embutido?.documentoRepetidoSegue, consultando, nExtras: (extras.data ?? []).length, foto, nAnexos: pendentes.length }));

  useEffect(() => {
    if (existente.data) {
      if (formCarregado && (f !== formCarregado || foto || pendentes.length)) return;
      const d = existente.data;
      const carregado: Form = { ...d, versao: d.atualizado_em, enderecos: d.enderecos ?? [], contatos: d.contatos ?? [], campos_extras: d.campos_extras ?? {} };
      setFormCarregado(carregado);
      setF(carregado);
    } else if (!id && me && rota !== "transportadoras" && !f.vendedor_id) {
      setF((x) => ({ ...x, vendedor_id: me.funcionario_id }));
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- carrega só quando chegam os dados; o formulário em edição não pode disparar a recarga
  }, [existente.data, me, id]);

  // menu lateral acompanha a seção visível
  const secao = useSecaoVisivel();

  const set = <K extends keyof Form>(k: K, v: Form[K]) => setF((x) => ({ ...x, [k]: v }));
  // PERM-17: o que o servidor mandou oculto ou mascarado. Só existe num cadastro já gravado.
  const prot = id ? existente.data : undefined;
  const alvo = (campo: string) => (id ? { recurso: cfg.papel, id, campo } : undefined);
  const protegido = (campo: "documento" | "rg" | "data_nascimento" | "email" | "telefone" | "celular" | "fax", rotulo: string, classe: Classe, filho: ReactNode, span?: 2) => (
    <CampoProtegido rotulo={rotulo} span={span} alvo={alvo(campo)} classe={classe} valor={f[campo]} restricoes={prot} aoAlterar={() => set(campo, "")}>
      {filho}
    </CampoProtegido>
  );
  // nas listas o «revelar» vai pela posição no cadastro gravado; a linha nova não tem o que proteger
  const posicao = (lista: { id?: string }[] | null | undefined, linha: { id?: string }) => (linha.id ? (lista ?? []).findIndex((x) => x.id === linha.id) : -1);
  const doEndereco = (i: number, campo: "cep" | "logradouro" | "numero" | "complemento", rotulo: string, filho: ReactNode, span?: 2) => {
    const n = posicao(prot?.enderecos, f.enderecos[i]);
    return (
      <CampoProtegido rotulo={rotulo} span={span} alvo={n < 0 ? undefined : alvo(`enderecos.${n}.${campo}`)} classe="contato" valor={f.enderecos[i][campo]} restricoes={prot} aoAlterar={() => setEnd(i, campo, "")}>
        {filho}
      </CampoProtegido>
    );
  };
  const doContato = (i: number, filho: ReactNode) => {
    const n = posicao(prot?.contatos, f.contatos[i]);
    if (n < 0) return filho;
    if (oculto(prot, "contato")) return <input value="" placeholder={OCULTO} disabled readOnly aria-label="Contato" />;
    if (!mascarado(f.contatos[i].valor)) return filho;
    return <LinhaProtegida rotulo="Contato" alvo={alvo(`contatos.${n}.valor`)!} classe="contato" valor={f.contatos[i].valor} restricoes={prot} aoAlterar={() => setCont(i, "valor", "")} />;
  };
  const err = (k: string) => erros[k];
  const flash = (k: string) => (preenchidos.has(k) ? "filled" : "");

  // CNPJ e CEP se consultam sozinhos (CNPJ-62): só o que está vazio, ou veio da consulta anterior, é trocado
  const fRef = useRef(f);
  fRef.current = f;
  const noBotao = useRef(false);
  /** O que as consultas puseram, por endereço (o «0» leva também razão social, nome e contato): só isso é trocado ou desfeito. */
  const escritores = useRef<Record<number, Escritor>>({});
  const escritor = (i: number) =>
    (escritores.current[i] ??= criarEscritor(
      () => {
        const x = fRef.current;
        const e = x.enderecos[i] ?? novoEndereco(i === 0);
        return i ? doEnderecoNaConsulta(e) : { razao_social: x.razao_social, nome: x.nome, email: x.email, telefone: x.telefone, ...doEnderecoNaConsulta(e) };
      },
      (mudancas) => {
        const topo = Object.fromEntries(Object.entries(mudancas).filter(([k]) => TOPO.includes(k)));
        const end = Object.fromEntries(Object.entries(mudancas).filter(([k]) => !TOPO.includes(k)));
        const aplicar = (x: Form): Form => {
          if (!Object.keys(end).length) return { ...x, ...topo };
          const enderecos = x.enderecos.length > i ? x.enderecos : [...x.enderecos, novoEndereco(true)];
          return { ...x, ...topo, enderecos: enderecos.map((a, j) => (j === i ? { ...a, ...(i === 0 ? { principal: true } : {}), ...end } : a)) };
        };
        fRef.current = aplicar(fRef.current);
        setF(aplicar);
      },
    ));
  const realcar = (mudancas: Record<string, unknown>, i = 0) => {
    const chaves = Object.keys(mudancas);
    if (chaves.length) setPreenchidos(new Set([...chaves.filter((k) => TOPO.includes(k)), ...(chaves.some((k) => !TOPO.includes(k)) ? ["end" + i] : [])]));
  };
  // M2: cadastro gravado não é trocado sozinho; o aviso da consulta diz isso, para não parecer que o campo já é o da Receita
  const [mantido, setMantido] = useState("");

  /** A razão social e o endereço como estão gravados: o que «Buscar dados» pode trocar, e para onde o desfazer volta. */
  const comoSalvo = (): Record<string, unknown> => {
    if (!existente.data) return {};
    // o endereço gravado só vale para a própria linha: removido o 1º, o seguinte não o recebe de volta
    const gravado = existente.data.enderecos?.[0];
    return { razao_social: existente.data.razao_social, ...(gravado && fRef.current.enderecos[0]?.id === gravado.id ? doEnderecoNaConsulta(gravado) : {}) };
  };
  const aplicarReceita = (r: EmpresaReceita, atualizarGravado: boolean) => {
    const n = normalizarReceita(r, { titulo: tituloNome, mascararTelefone: true });
    // «Buscar dados» num cadastro gravado também atualiza o que está como foi salvo; a consulta automática, não
    const gravado = atualizarGravado ? comoSalvo() : {};
    const mudancas = escritor(0).preencher({ razao_social: n.razao_social, nome: n.fantasia, email: n.email, telefone: n.telefone, ...n.endereco }, [BLOCO_ENDERECO], undefined, gravado);
    realcar(mudancas);
    setMantido(id && !atualizarGravado && !mesmoTexto(fRef.current.razao_social, n.razao_social) ? "Para alterar, toque em «Buscar dados»." : "");
  };
  /** Outro documento (ou nenhum): sai o que a consulta tinha preenchido e ninguém mexeu. */
  const desfazerConsulta = () => {
    consulta.esquecer();
    escritor(0).desfazer("documento", comoSalvo());
  };
  const consulta = useCnpjAuto({
    conhecido: existente.data?.documento,
    aoAchar: (r) => {
      const pedido = noBotao.current;
      noBotao.current = false;
      aplicarReceita(r, pedido);
      setErros({});
      const { alerta, situacao } = normalizarReceita(r);
      if (alerta || pedido) toast(alerta ? `CNPJ com situação ${situacao}. Confira antes de salvar.` : "Dados do CNPJ preenchidos", alerta ? "erro" : "ok");
    },
    aoFalhar: (e) => {
      if (noBotao.current) toast(mensagemErroCNPJ(e), "erro");
      noBotao.current = false;
    },
    aoSair: () => escritor(0).desfazer("documento", comoSalvo()),
  });
  const estadoCnpj = consulta.estado(f.documento ?? "");
  const buscando = estadoCnpj.fase === "buscando";
  const cnpjAviso = estadoCnpj.fase === "falha" && !ehSemPermissao(estadoCnpj.erro) ? mensagemErroCNPJ(estadoCnpj.erro) : "";
  const buscarCNPJ = () => {
    if (limparCNPJ(f.documento).length !== 14) return setErros((e) => ({ ...e, documento: "Informe os 14 caracteres do CNPJ." }));
    noBotao.current = true;
    if (!consulta.consultar(f.documento ?? "")) {
      noBotao.current = false;
      setErros((e) => ({ ...e, documento: "CNPJ inválido. Confira os dígitos." }));
    }
  };

  const cep = useCepAuto({
    aoAchar: (r, lido, campo) => {
      const i = Number(campo.slice(3));
      const e = fRef.current.enderecos[i];
      if (!e || digits(e.cep) !== lido) return;
      realcar(escritor(i).preencherCEP(r), i);
    },
    // melhor-esforço: o CEP que não se acha, a pessoa preenche (sem o endereço que a consulta tinha posto para outro CEP)
    aoFalhar: (_, lido, campo) => {
      const i = Number(campo.slice(3));
      if (digits(fRef.current.enderecos[i]?.cep) === lido) escritor(i).cepFalhou(lido, comoSalvo());
    },
    aoSair: (campo) => escritor(Number(campo.slice(3))).desfazer("cep"),
  });
  // cada endereço tem a sua ordem: o CEP do 2 não derruba a resposta do 1
  const digitarCEP = (i: number, texto: string) => {
    setEnd(i, "cep", texto);
    cep.digitou(texto, `end${i}`);
  };
  const aoSairDoCEP = (i: number) => {
    const e = f.enderecos[i];
    if (!e || e.logradouro) return;
    if (cep.estado(e.cep ?? "", `end${i}`).fase === "falha") cep.consultar(e.cep ?? "", `end${i}`);
    else cep.digitou(e.cep ?? "", `end${i}`);
  };

  // cadastro novo que já chega com o CNPJ (virar cliente, foto da fachada): consulta ao abrir; abrir um gravado não consulta
  useEffect(() => {
    if (!id && embutido?.inicial?.documento) consulta.digitou(limparCNPJ(embutido.inicial.documento));
    // eslint-disable-next-line react-hooks/exhaustive-deps -- só na abertura
  }, []);

  const setEnd = (i: number, k: keyof Schemas["Endereco"], v: unknown) => setF((x) => ({ ...x, enderecos: x.enderecos.map((e, j) => (j === i ? { ...e, [k]: v } : k === "principal" && v ? { ...e, principal: false } : e)) }));
  // as linhas de baixo sobem: o que a consulta guardava por posição deixa de valer (nada mais é trocado sozinho nelas)
  const removerEndereco = (i: number) => {
    for (let j = i; j < f.enderecos.length; j++) {
      if (j) delete escritores.current[j]; // a do «0» fica: guarda razão social e nome, e só desfaz o que ainda estiver igual
      cep.esquecer(`end${j}`);
    }
    if (!i) escritores.current[0]?.soltar(BLOCO_ENDERECO.campos);
    set("enderecos", idsEnderecos.remover(f.enderecos, i));
  };
  const setCont = (i: number, k: keyof Schemas["Contato"], v: unknown) => setF((x) => ({ ...x, contatos: x.contatos.map((e, j) => (j === i ? { ...e, [k]: v } : e)) }));

  const voltarDoFormulario = useVoltarOu(id ? `/cadastros/${rota}/${id}` : `/cadastros/${rota}`);
  // um segundo toque (no botão do pé ou no do topo) enquanto grava não envia outro cadastro
  const gravando = useRef(false);
  // o celular desfaz as entradas de etapa do histórico antes de trocar de tela
  const antesDeSair = useRef<() => Promise<void>>(undefined);
  const salvar = async (eNovo = false) => {
    if (gravando.current || (id && !f.versao)) return;
    gravando.current = true;
    setSalvando(true);
    setErros({});
    const body = { ...f } as Record<string, unknown>;
    for (const k of ["id", "codigo", "papel", "documento_formatado", "situacao", "vendedor_nome", "foto_id", "criado_por", "criado_em", "atualizado_em", "limite_em_uso", "em_aberto", "comprado_12_meses", "limite_comprometido", "limite_zero_vale", "rede", "campos_ocultos", "campos_revelaveis"]) delete body[k];
    // PERM-17: com campo restrito, a linha gravada fica mesmo vazia na tela, e o id vai junto para o servidor manter o que não se vê.
    const manter = (linha: { id?: string }) => !!linha.id && restrito(prot);
    body.enderecos = f.enderecos.filter((e) => e.cep || e.logradouro || e.cidade || manter(e)).map(({ tipo_nome: _t, ...e }) => ({ ...e, tipo_endereco_id: e.tipo_endereco_id || undefined }));
    body.contatos = f.contatos.filter((c) => c.valor || manter(c)).map(({ tipo_nome: _t, ...c }) => ({ ...c, tipo_contato_id: c.tipo_contato_id || undefined }));
    if (!body.vendedor_id) delete body.vendedor_id;
    if (!body.limite_credito) delete body.limite_credito;
    if (rota !== "clientes" || (body.matriz_id ?? "") === (id ? existente.data?.matriz_id ?? "" : "")) delete body.matriz_id; // CRED-02: só manda quando mudou
    if (!body.tipo_contribuinte) delete body.tipo_contribuinte;
    else body.tipo_contribuinte = Number(body.tipo_contribuinte);
    try {
      const salvo = embutido?.salvar
        ? await embutido.salvar(body as Schemas["PessoaInput"])
        : id
        ? await api.call(api.client.PUT(`/${rota}/{id}` as "/clientes/{id}", { params: { path: { id } }, body: body as Schemas["PessoaEdicao"] }))
        : await api.call(api.client.POST(`/${rota}` as "/clientes", { body: body as Schemas["PessoaInput"] }));
      if (foto && !embutido?.salvar) await api.upload(`/${rota}/${salvo.id}/foto`, foto, "foto", "PUT").catch((e) => toast(msgFixa(e, "A foto não foi enviada. Tente novamente na ficha."), "erro"));
      if (!embutido?.salvar) for (const a of pendentes) await api.upload(`/anexos?entidade=${cfg.papel}&entidade_id=${salvo.id}`, a).catch((e) => toast(msgFixa(e, `O anexo ${a.name} não foi enviado.`), "erro"));
      qc.invalidateQueries({ queryKey: [rota] });
      qc.invalidateQueries({ queryKey: ["total"] });
      toast(embutido?.aviso ?? (id ? `${capitalizar(cfg.nome)} atualizad${cfg.artigo}` : `${capitalizar(cfg.nome)} cadastrad${cfg.artigo}`));
      if (embutido) embutido.aoSalvar(salvo);
      else if (eNovo) {
        setF({ ...vazio(), vendedor_id: me?.funcionario_id });
        setVendedorEditado(false);
        setPendentes([]);
        setFoto(null);
        setSemDoc(false);
        escritores.current = {};
        consulta.esquecer();
        f.enderecos.forEach((_, i) => cep.esquecer(`end${i}`));
        setRodada((r) => r + 1);
        if (emEtapas) et.ir(0);
        else window.scrollTo({ top: 0, behavior: "smooth" });
      } else {
        saida.liberar();
        // no celular a ficha não pode voltar ao formulário: a edição volta a ela e o cadastro novo toma o lugar dele
        if (noCelular && id) voltarDoFormulario();
        else if (noCelular) {
          await antesDeSair.current?.();
          await nav({ to: `/cadastros/${rota}/${salvo.id}`, replace: true });
        } else nav({ to: `/cadastros/${rota}/${salvo.id}` });
      }
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        toast(msgCampos(e), "erro", acaoConflitoDeEdicao(e));
        // leva ao primeiro campo com erro; no passo a passo, antes à etapa dele (o documento mora na etapa 1)
        irParaErro(noCelular ? (el) => !!irAoErroCelular.current?.(el, !!e.fields.documento) : emEtapas ? (el) => (e.fields.documento ? et.irPara("documento") : et.irParaErro(el)) : undefined);
      } else toast(e instanceof ArmazemIndisponivel ? e.message : "Não foi possível salvar agora.", "erro"); // ROB-90: o cadastro sem sinal que o aparelho não guardou
    } finally {
      gravando.current = false;
      setSalvando(false);
    }
  };
  novoRef.current = !id;

  // dentro de outra tela (venda, campo): o CNPJ já cadastrado vira o escolhido, sem sair de onde a pessoa está
  const usarCadastro = async (achado: string) => {
    try {
      embutido?.aoSalvar(await api.call(api.client.GET(`/${rota}/{id}` as "/clientes/{id}", { params: { path: { id: achado } } })));
    } catch (e) {
      toast(msgFixa(e, "Não foi possível abrir o cadastro. Tente novamente."), "erro");
    }
  };

  useAtalhoSalvar(salvar);


  const tipo = f.tipo_pessoa;
  const secoes = [
    ["s-dados", "Dados gerais"],
    ["s-end", `Endereços`, f.enderecos.length],
    ["s-cont", "Contatos", f.contatos.length],
    ...(rota === "clientes" ? [["s-cred", "Crédito"]] : []),
    ...(rota !== "transportadoras" ? [["s-extra", "Campos extras"]] : []),
    ...(rota !== "transportadoras" ? [["s-anexos", rota === "clientes" ? "Foto e anexos" : "Anexos"]] : []),
    ["s-obs", "Observações"],
  ] as [string, string, number?][];

  const de = (id: string) => (emEtapas ? { "data-etapa": id } : {});
  const alterarTipo = (tipo_pessoa: Form["tipo_pessoa"]) =>
    setF((x) => ({ ...x, tipo_pessoa, documento: documentoAoTrocarTipo(x.documento, x.tipo_pessoa, tipo_pessoa), orgao_publico: x.orgao_publico && tipo_pessoa === "PJ" }));
  const setDocumento = (d: string) => {
    setSemDoc(false);
    consulta.digitou(d);
    setErros(({ documento: _d, ...r }) => r);
    setF((x) => {
      const tipo_pessoa = d ? (/^\d{1,11}$/.test(d) ? "PF" : "PJ") : x.tipo_pessoa;
      return { ...x, documento: d, tipo_pessoa, orgao_publico: x.orgao_publico && tipo_pessoa === "PJ" };
    });
  };
  // O vendedor padrão chega com o `me` e é preenchido num efeito, depois do primeiro render: fica fora da comparação,
  // e só outra escolha de vendedor suja o cadastro.
  const base = JSON.stringify({ ...vazio(), vendedor_id: undefined });
  const vendedorAlterado = vendedorEditado && f.vendedor_id !== me?.funcionario_id;
  // ROB-21: o assistente tem o próprio aviso (`sujo` abaixo); o formulário completo (novo ou edição) usa o gancho de saída segura.
  const sujoNovo = () => JSON.stringify({ ...f, vendedor_id: undefined }) !== base || vendedorAlterado || !!foto || pendentes.length > 0 || semDoc;
  const sujoForm = id ? !!formCarregado && (JSON.stringify(f) !== JSON.stringify(formCarregado) || !!foto || pendentes.length > 0) : sujoNovo();
  // no celular o «voltar» do aparelho também não joga fora o que foi digitado no passo a passo (CEL-01)
  const saida = useSaidaSegura(!embutido && (!emEtapas || (celular && !duplicado)) && sujoForm);
  // O carregamento volta cedo só depois de todos os ganchos (regra dos ganchos: a mesma ordem em todo render).
  if (id && existente.isLoading) return <Spinner />;
  // sem isto a falha abria o formulário vazio, como se fosse um cadastro novo, e salvar apagaria os dados (TD-ERRO-LISTAS-e)
  if (id && erroDoDetalhe(existente)) return <ErroCarregar q={existente} oque={`o cadastro ${cfg.artigo === "a" ? "da" : "do"} ${cfg.nome}`} />;
  // UX-30: 404 (link velho ou cadastro de outra empresa): o formulário abria vazio como cadastro novo e «Salvar» faria PUT num id que não existe.
  if (id && detalheNaoEncontrado(existente))
    return <NaoEncontrado titulo={`${capitalizar(cfg.nome)} não encontrad${cfg.artigo}`} text="Ele pode ter sido excluído." voltar={`/cadastros/${rota}`} />;
  const irCompleto = async () => {
    await antesDeSair.current?.();
    await nav({ to: `/cadastros/${rota}/novo` as never, search: { completo: 1 } as never, replace: true });
  };
  const voltarEtapas = async () => {
    // estrangeiro e cadastro já preenchido sem documento seguem para Dados (o passo 1 exigiria um documento válido)
    const semDocumento = f.tipo_pessoa === "EX" || (!limparCNPJ(f.documento) && !!(f.nome || f.razao_social));
    if (semDocumento) {
      setSemDoc(true);
      et.irPara("dados");
    } else et.ir(0);
    await nav({ to: `/cadastros/${rota}/novo` as never, search: {} as never, replace: true });
    return semDocumento ? 1 : 0; // a etapa do celular
  };

  const ufConsulta = enderecoPrincipal(f.enderecos)?.uf ?? "";
  const campoIE = (
    <Field como="div" label="Inscrição estadual" error={err("ie")}>
      <div className="inchk">
        <Input className="mono" aria-label="Inscrição estadual" value={f.ie_isento ? "" : f.ie} disabled={!!f.ie_isento} onChange={(e) => set("ie", e.target.value)} placeholder={f.ie_isento ? "Isento" : ""} />
        <label className="ck">
          <input type="checkbox" checked={!!f.ie_isento} onChange={(e) => set("ie_isento", e.target.checked)} /> Isento
        </label>
      </div>
    </Field>
  );
  const secDados = (
    <section className="fsec reveal" id="s-dados" {...de("dados contato")}>
      <header>
        <h2>Dados gerais</h2>
        <p>Tipo de pessoa, documentos e contato principal.</p>
      </header>
      {!emEtapas && (
      <div className="type-pick" role="radiogroup" aria-label={`Tipo de ${cfg.nome}`} {...radiosTeclado(true)}>
        {(
          [
            ["PF", "Pessoa física", "CPF", User],
            ["PJ", "Pessoa jurídica", "CNPJ", Buildings],
            ["EX", "Estrangeiro", "Documento estrangeiro", Globe],
          ] as const
        ).map(([v, l, s, Ic]) => (
          <button key={v} type="button" role="radio" aria-checked={tipo === v} onClick={() => alterarTipo(v)}>
            <Ic className="ic" />
            <b>{l}</b>
            <small>{s}</small>
          </button>
        ))}
      </div>
      )}

      {tipo === "PJ" && (
        <div className="fgrid g4" key="pj" {...de("dados")}>
          {!emEtapas && (
          protegido("documento", "CNPJ", "pessoal", (
            <Field como="div" label="CNPJ" span={2} error={err("documento")}>
              <div className="inbtn inbtn-quebra">
                <Input kind="cpfcnpj" className="mono" aria-label="CNPJ" value={maskCNPJ(f.documento ?? "")} onChange={(e) => { const v = limparCNPJ(e.target.value); set("documento", v); consulta.digitou(v); }} onKeyDown={(e) => { if (e.key === "Enter" && estadoCnpj.fase === "falha") { e.preventDefault(); buscarCNPJ(); } }} placeholder="00.000.000/0000-00" data-testid="documento" />
                <button className="btn" type="button" onClick={buscarCNPJ} disabled={buscando} data-testid="buscar-cnpj">
                  {buscando ? <Spinner /> : <MagnifyingGlass className="ic" />}
                  {buscando ? "Buscando…" : "Buscar dados"}
                </button>
              </div>
              <CnpjStatus estado={estadoCnpj} mantido={mantido} onBuscarDeNovo={buscarCNPJ} dica="A razão social e o endereço são preenchidos automaticamente a partir do número." />
              {duplicado && !emEtapas && (
                <p className="nota-duplicado" role="status" data-testid="documento-duplicado">
                  Já existe {cfg.nome} com este documento: <Link to={`/cadastros/${rota}/${duplicado.id}`}>{duplicado.nome}</Link>.
                </p>
              )}
            </Field>
          ), 2)
          )}
          {situacaoVendedor()}
          <Field label="Razão social" span={2} error={err("razao_social")} className={flash("razao_social")}>
            <Input value={f.razao_social} onChange={(e) => set("razao_social", e.target.value)} />
          </Field>
          <Field label="Nome fantasia" span={2} req error={err("nome")} className={flash("nome")}>
            <Input value={f.nome} onChange={(e) => set("nome", e.target.value)} data-testid="nome" />
          </Field>
          {rota === "clientes" && !embutido?.salvar ? (
            <div className="consulta-cadastro-sefaz-campo">
              {campoIE}
              <ConsultaCadastroSEFAZ
                key={JSON.stringify([id, ufConsulta, f.documento, f.ie, f.ie_isento, f.tipo_contribuinte])}
                uf={ufConsulta}
                cnpj={f.documento ?? ""}
                ie={f.ie_isento ? "" : f.ie ?? ""}
                aplicar={(s) => setF((x) => ({
                  ...x, ie: s.ie || (s.indicador_ie === 9 ? "" : x.ie), ie_isento: s.indicador_ie === 2, tipo_contribuinte: s.indicador_ie,
                }))}
              />
            </div>
          ) : campoIE}
          {rota === "clientes" && f.tipo_pessoa === "PJ" && (
            <div className="f s2">
              <div className="toggle-row">
                <b>Entidade da administração pública</b>
                <Switch checked={!!f.orgao_publico} onChange={(v) => set("orgao_publico", v)} label="Entidade da administração pública" />
              </div>
            </div>
          )}
          {rota !== "transportadoras" && (
            <Field label="Tipo de contribuinte">
              <Select value={String(f.tipo_contribuinte ?? "")} onChange={(e) => set("tipo_contribuinte", (e.target.value ? Number(e.target.value) : undefined) as never)} placeholder="Selecione" options={[{ value: "1", label: "Contribuinte ICMS" }, { value: "2", label: "Contribuinte isento" }, { value: "9", label: "Não contribuinte" }]} />
            </Field>
          )}
          <Field label="Inscrição municipal">
            <Input value={f.im} onChange={(e) => set("im", e.target.value)} />
          </Field>
          {rota !== "transportadoras" && (
            <Field label="Inscrição SUFRAMA">
              <Input value={f.suframa} onChange={(e) => set("suframa", e.target.value)} />
            </Field>
          )}
          <Field label="Responsável">
            <Input value={f.responsavel} onChange={(e) => set("responsavel", e.target.value)} placeholder="Pessoa de contato na empresa" />
          </Field>
        </div>
      )}
      {tipo === "PF" && (
        <div className="fgrid g4" key="pf" {...de("dados")}>
          <Field label="Nome completo" span={2} req error={err("nome")}>
            <Input value={f.nome} onChange={(e) => set("nome", e.target.value)} data-testid="nome" />
          </Field>
          {!emEtapas && (
          protegido("documento", "CPF", "pessoal", (
            <Field label="CPF" error={err("documento")}>
              <Input kind="cpfcnpj" className="mono" value={cpfComLetra(f.documento) ? f.documento : maskCPF(f.documento ?? "")} onChange={(e) => set("documento", cpfDigitado(e.target.value))} placeholder="000.000.000-00" inputMode="numeric" data-testid="documento" />
            </Field>
          ))
          )}
          {protegido("rg", "RG", "pessoal", (
            <Field label="RG">
              <Input value={f.rg} onChange={(e) => set("rg", e.target.value)} />
            </Field>
          ))}
          {protegido("data_nascimento", "Data de nascimento", "pessoal", (
            <Field label="Data de nascimento" error={err("data_nascimento")}>
              <Input type="date" value={f.data_nascimento} onChange={(e) => set("data_nascimento", e.target.value)} />
            </Field>
          ))}
          {situacaoVendedor()}
        </div>
      )}
      {tipo === "EX" && (
        <div className="fgrid g4" key="ex" {...de("dados")}>
          <Field label="Nome" span={2} req error={err("nome")}>
            <Input value={f.nome} onChange={(e) => set("nome", e.target.value)} data-testid="nome" />
          </Field>
          {protegido("documento", "Documento estrangeiro", "pessoal", (
            <Field label="Documento estrangeiro" error={err("documento")}>
              <Input value={f.documento} onChange={(e) => set("documento", e.target.value)} />
            </Field>
          ))}
          <Field label="País">
            <Input value={f.pais} onChange={(e) => set("pais", e.target.value)} placeholder="Estados Unidos" />
          </Field>
          {situacaoVendedor()}
        </div>
      )}
      <div className="divider" {...de("contato")} />
      <div className="fgrid g4" {...de("contato")}>
        {protegido("email", "E-mail", "contato", (
          <Field label="E-mail" error={err("email")} className={flash("email")}>
            <Input kind="email" value={f.email} onChange={(e) => set("email", e.target.value)} placeholder="nome@empresa.com.br" />
          </Field>
        ))}
        {protegido("telefone", rota === "clientes" ? "Telefone comercial" : "Telefone", "contato", (
          <Field label={rota === "clientes" ? "Telefone comercial" : "Telefone"} className={flash("telefone")}>
            <Input kind="telefone" value={f.telefone} onChange={(e) => set("telefone", maskPhone(e.target.value))} placeholder="(00) 0000-0000" inputMode="tel" />
          </Field>
        ))}
        {protegido("celular", "Celular", "contato", (
          <Field label="Celular">
            <Input kind="telefone" value={f.celular} onChange={(e) => set("celular", maskPhone(e.target.value))} placeholder="(00) 00000-0000" inputMode="tel" />
          </Field>
        ))}
        {rota === "clientes" && (
          <>
            <Field label="Site">
              <Input value={f.site} onChange={(e) => set("site", e.target.value)} placeholder="www.empresa.com.br" />
            </Field>
            {protegido("fax", "FAX", "contato", (
              <Field label="FAX">
                <Input value={f.fax} onChange={(e) => set("fax", maskPhone(e.target.value))} />
              </Field>
            ))}
          </>
        )}
      </div>
      {rota === "clientes" && <Consentimento id={id} emailAlterado={!!id && (f.email ?? "").trim().toLowerCase() !== (existente.data?.email ?? "").trim().toLowerCase()} />}
      {rota === "clientes" && id && <EtiquetasCliente id={id} />}
    </section>
  );
  const secEnderecos = (
    <section className="fsec reveal" id="s-end" {...de("endereco")}>
      <header>
        <h2>Endereços</h2>
        <p>Cadastre quantos forem necessários. O principal é usado nas notas fiscais. O CEP preenche o restante.</p>
        <button className="btn ghost hbtn" type="button" onClick={() => set("enderecos", [...f.enderecos, novoEndereco(f.enderecos.length === 0)])}>
          <Plus className="ic" />
          Adicionar endereço
        </button>
      </header>
      {f.enderecos.length > 0 && <ErroOpcoes q={tiposEnd} oque="os tipos de endereço" />}
      {f.enderecos.length === 0 && <p className="muted small">Nenhum endereço.</p>}
      {f.enderecos.map((e, i) => (
        <div className={`rep ${flash("end" + i)}`} key={idsEnderecos.chave(i)}>
          <div className="rep-head">
            <select className="mini" value={e.tipo_endereco_id ?? ""} onChange={(ev) => setEnd(i, "tipo_endereco_id", ev.target.value || undefined)} aria-label="Tipo de endereço">
              <option value="">Tipo</option>
              {(tiposEnd.data ?? []).map((t) => (
                <option key={t.id} value={t.id}>
                  {t.nome}
                </option>
              ))}
            </select>
            <label className="ck">
              <input type="radio" name="principal" checked={!!e.principal} onChange={() => setEnd(i, "principal", true)} /> Principal
            </label>
            <button className="icon-btn rm" type="button" aria-label="Remover endereço" onClick={() => removerEndereco(i)}>
              <Trash className="ic" />
            </button>
          </div>
          <div className="fgrid g4">
            {doEndereco(i, "cep", "CEP", (
              <Field label="CEP" error={err(`enderecos[${i}].cep`)}>
                <Input kind="cep" className="mono" value={maskCEP(e.cep ?? "")} onChange={(ev) => digitarCEP(i, ev.target.value)} onBlur={() => aoSairDoCEP(i)} placeholder="00000-000" inputMode="numeric" />
              </Field>
            ))}
            {doEndereco(i, "logradouro", "Logradouro", (
              <Field label="Logradouro" span={2}>
                <Input value={e.logradouro} onChange={(ev) => setEnd(i, "logradouro", ev.target.value)} />
              </Field>
            ), 2)}
            {doEndereco(i, "numero", "Número", (
              <Field label="Número">
                <Input value={e.numero} onChange={(ev) => setEnd(i, "numero", ev.target.value)} />
              </Field>
            ))}
            {doEndereco(i, "complemento", "Complemento", (
              <Field label="Complemento">
                <Input value={e.complemento} onChange={(ev) => setEnd(i, "complemento", ev.target.value)} />
              </Field>
            ))}
            <Field label="Bairro">
              <Input value={e.bairro} onChange={(ev) => setEnd(i, "bairro", ev.target.value)} />
            </Field>
            <Field label="Cidade">
              <CidadeInput
                value={e.cidade ?? ""}
                uf={e.uf ?? ""}
                aria-label="Cidade"
                aoTexto={(v) => setF((x) => ({ ...x, enderecos: x.enderecos.map((en, j) => (j === i ? { ...en, cidade: v, codigo_ibge: "" } : en)) }))}
                aoEscolher={(m) => setF((x) => ({ ...x, enderecos: x.enderecos.map((en, j) => (j === i ? { ...en, cidade: m.nome, uf: m.uf, codigo_ibge: m.codigo } : en)) }))}
              />
            </Field>
            <Field label="UF" error={err(`enderecos[${i}].uf`)}>
              <Select value={e.uf ?? ""} onChange={(ev) => setF((x) => ({ ...x, enderecos: x.enderecos.map((en, j) => (j === i ? { ...en, uf: ev.target.value, codigo_ibge: "" } : en)) }))} placeholder="—" options={UFS.map((u) => ({ value: u, label: u }))} />
            </Field>
          </div>
        </div>
      ))}
    </section>
  );
  const secContatos = (
    <section className="fsec reveal" id="s-cont" {...de("contato")}>
      <header>
        <h2>Contatos</h2>
        <p>Pessoas e canais extras (WhatsApp, e-mail do financeiro…).</p>
        <button className="btn ghost hbtn" type="button" onClick={() => set("contatos", [...f.contatos, { valor: "", nome: "", tipo_contato_id: tiposCont.data?.[0]?.id }])}>
          <Plus className="ic" />
          Adicionar contato
        </button>
      </header>
      {f.contatos.length > 0 && <ErroOpcoes q={tiposCont} oque="os tipos de contato" />}
      {f.contatos.length === 0 && <p className="muted small">Nenhum contato extra.</p>}
      {f.contatos.map((c, i) => (
        <div className="crow" key={idsContatos.chave(i)}>
          <select className="mini" value={c.tipo_contato_id ?? ""} onChange={(e) => setCont(i, "tipo_contato_id", e.target.value || undefined)} aria-label="Tipo de contato">
            <option value="">Tipo</option>
            {(tiposCont.data ?? []).map((t) => (
              <option key={t.id} value={t.id}>
                {t.nome}
              </option>
            ))}
          </select>
          <input value={c.nome ?? ""} onChange={(e) => setCont(i, "nome", e.target.value)} placeholder="Nome (ex.: Marcos – compras)" aria-label="Nome do contato" />
          {doContato(i, (
            <input value={c.valor ?? ""} onChange={(e) => setCont(i, "valor", e.target.value)} placeholder="Contato" aria-label="Contato" className={err(`contatos[${i}].valor`) ? "invalid" : ""} />
          ))}
          <button className="icon-btn rm" type="button" aria-label="Remover contato" onClick={() => set("contatos", idsContatos.remover(f.contatos, i))}>
            <Trash className="ic" />
          </button>
        </div>
      ))}
    </section>
  );
  const secCredito = rota === "clientes" && (
      <section className="fsec reveal" id="s-cred" {...de("credito")}>
        <header>
          <h2>Limite de crédito</h2>
          <p>Deixe em branco para não limitar.</p>
        </header>
        <div className="fgrid g4">
          <CampoProtegido rotulo="Limite" alvo={alvo("limite_credito")} classe="credito" valor={f.limite_credito} restricoes={prot} aoAlterar={() => set("limite_credito", "")}>
            <Field label="Limite" error={err("limite_credito")}>
              <div className="money">
                <i>R$</i>
                <Input className="num" value={f.limite_credito ?? ""} onChange={(e) => set("limite_credito", e.target.value.replace(/[^\d,.]/g, ""))} placeholder="0,00" inputMode="decimal" aria-label="Limite de crédito" />
              </div>
            </Field>
          </CampoProtegido>
          {((condicoes.data?.length ?? 0) > 0 || opcoesFalharam(condicoes)) && (
            <Field label={rota === "clientes" ? "Condição de pagamento padrão (venda)" : "Condição de pagamento padrão (compra)"} span={2} hint="Preenche as novas vendas e compras; é possível alterar no documento.">
            {condicoes.data && (
              <Select
                value={f.condicao_pagamento_id ?? ""}
                onChange={(e) => set("condicao_pagamento_id", e.target.value)}
                placeholder="Nenhuma"
                options={(condicoes.data ?? []).filter((c) => c.ativa || c.id === f.condicao_pagamento_id).map((c) => ({ value: c.id, label: c.nome }))}
                aria-label="Condição de pagamento padrão"
                data-testid="condicao-padrao"
              />
            )}
            <ErroCondicoes />
          </Field>
          )}
          {rota === "clientes" && <Field como="grupo" label="Matriz (limite compartilhado)" span={2} error={err("matriz_id")} hint="Para filiais de uma rede: a matriz e as filiais dividem o mesmo limite de crédito.">
            <MatrizCampo valor={f.matriz_id ?? undefined} nome={matrizNome || existente.data?.rede?.matriz_nome} proprioId={id} onChange={(mid, nome) => { setMatrizNome(nome); set("matriz_id", mid); }} />
            {!!id && !!existente.data?.rede && f.matriz_id === (existente.data.matriz_id ?? "") && <RedeAviso rede={existente.data.rede} restricoes={existente.data} />}
          </Field>}
        </div>
        <div className="toggle-row">
          <LockSimpleOpen className="ic" />
          <div>
            <b>Permitir exceder o limite</b>
            <small>A venda é concluída mesmo quando o cliente já utilizou todo o crédito.</small>
          </div>
          <Switch checked={!!f.permite_exceder_limite} onChange={(v) => set("permite_exceder_limite", v)} label="Permitir exceder o limite" />
        </div>
      </section>
  );
  const secVenda = rota === "clientes" && (
      <section className="fsec reveal" id="s-venda" {...de("credito")} data-testid="cliente-venda">
        <header>
          <h2>Venda</h2>
          <p>Em espera exibe um aviso e permite a venda; bloqueado impede gerar a venda (o orçamento continua permitido) e apenas o gerente libera.</p>
        </header>
        <div className="fgrid g4">
          <Field label="Situação para venda" error={err("venda_situacao")}>
            <Select
              value={f.venda_situacao ?? "liberado"}
              onChange={(e) => set("venda_situacao", e.target.value as never)}
              options={[
                { value: "liberado", label: "Liberado" },
                { value: "em_espera", label: "Em espera (avisa)" },
                { value: "bloqueado", label: "Bloqueado (impede)" },
              ]}
              aria-label="Situação para venda"
              data-testid="venda-situacao"
            />
          </Field>
          {f.venda_situacao === "liberado" && !!existente.data?.venda_situacao && existente.data.venda_situacao !== "liberado" && (
            <Field label="Código de gerente" req span={2} error={err("venda_codigo_gerente")} hint="Apenas o gerente pode retirar o cliente da espera ou do bloqueio.">
              <Input type="password" value={f.venda_codigo_gerente ?? ""} onChange={(e) => set("venda_codigo_gerente", e.target.value)} autoComplete="off" aria-label="Código de gerente" data-testid="venda-codigo-gerente" />
            </Field>
          )}
          {(f.venda_situacao ?? "liberado") !== "liberado" && (
            <>
              <Field label="Motivo" req span={2} error={err("venda_motivo")}>
                <Input value={f.venda_motivo ?? ""} maxLength={300} onChange={(e) => set("venda_motivo", e.target.value)} placeholder="Ex.: cheque devolvido" aria-label="Motivo" data-testid="venda-motivo" />
              </Field>
              <Field label="Liberar em" error={err("venda_libera_em")} hint="Nessa data volta a liberado automaticamente.">
                <Input type="date" value={f.venda_libera_em ?? ""} onChange={(e) => set("venda_libera_em", e.target.value)} aria-label="Liberar em" data-testid="venda-libera-em" />
              </Field>
            </>
          )}
        </div>
      </section>
  );
  const secPagamento = rota === "fornecedores" && ((condicoes.data?.length ?? 0) > 0 || opcoesFalharam(condicoes)) && (
      <section className="fsec reveal" id="s-cond" {...de("credito")}>
        <header>
          <h2>Pagamento</h2>
          <p>Condição de pagamento usada nas compras deste fornecedor.</p>
        </header>
        <div className="fgrid g4">
          <Field label="Condição de pagamento padrão (compra)" span={2} hint="Preenche as novas vendas e compras; é possível alterar no documento.">
            {condicoes.data && (
              <Select
                value={f.condicao_pagamento_id ?? ""}
                onChange={(e) => set("condicao_pagamento_id", e.target.value)}
                placeholder="Nenhuma"
                options={(condicoes.data ?? []).filter((c) => c.ativa || c.id === f.condicao_pagamento_id).map((c) => ({ value: c.id, label: c.nome }))}
                aria-label="Condição de pagamento padrão"
                data-testid="condicao-padrao"
              />
            )}
            <ErroCondicoes />
          </Field>
        </div>
      </section>
  );
  const secCompras = rota === "fornecedores" && (
      <section className="fsec reveal" id="s-compra" {...de("credito")}>
        <header>
          <h2>Compras</h2>
          <p>Em espera avisa ao comprar; bloqueado impede salvar compra ou gerar compra da cotação. Compras já salvas não são alteradas.</p>
        </header>
        <div className="fgrid g4">
          <Field label="Situação para compras" error={err("compra_situacao")}>
            <Select
              value={f.compra_situacao ?? "liberado"}
              onChange={(e) => set("compra_situacao", e.target.value as "liberado" | "em_espera" | "bloqueado")}
              options={[{ value: "liberado", label: "Liberado" }, { value: "em_espera", label: "Em espera" }, { value: "bloqueado", label: "Bloqueado" }]}
              aria-label="Situação para compras"
              data-testid="compra-situacao"
            />
          </Field>
          {(f.compra_situacao ?? "liberado") !== "liberado" && (
            <>
              <Field label="Motivo" req error={err("compra_motivo")} span={2}>
                <Input maxLength={300} value={f.compra_motivo ?? ""} onChange={(e) => set("compra_motivo", e.target.value)} placeholder="Ex.: atraso na entrega" aria-label="Motivo" data-testid="compra-motivo" />
              </Field>
              <Field label="Libera em" error={err("compra_libera_em")} hint="Opcional: nesta data volta a liberado automaticamente.">
                <Input type="date" value={f.compra_libera_em ?? ""} onChange={(e) => set("compra_libera_em", e.target.value)} aria-label="Libera em" data-testid="compra-libera-em" />
              </Field>
            </>
          )}
        </div>
      </section>
  );
  const secExtras = rota !== "transportadoras" && (
      <section className="fsec" id="s-extra" {...de("credito")}>
        <header>
          <h2>Campos extras</h2>
          <p>
            Campos personalizados da sua empresa. <Link to="/cadastros/auxiliares">Configurar campos</Link>
          </p>
        </header>
        {opcoesFalharam(extras) ? (
          <ErroOpcoes q={extras} oque="os campos extras" />
        ) : (extras.data ?? []).length === 0 ? (
          <p className="muted small">Nenhum campo extra configurado para {cfg.plural}.</p>
        ) : (
          <div className="fgrid g4">
            {(extras.data ?? []).map((c) => {
              const v = (f.campos_extras ?? {})[c.id] as string | number | boolean | undefined;
              const on = (val: string) => set("campos_extras", { ...(f.campos_extras ?? {}), [c.id]: val });
              return (
                <Field key={c.id} label={c.nome} req={c.obrigatorio} error={err(`campos_extras.${c.id}`)}>
                  {c.tipo === "lista" ? (
                    <Select value={String(v ?? "")} onChange={(e) => on(e.target.value)} placeholder="Selecione" options={c.opcoes.map((o) => ({ value: o, label: o }))} />
                  ) : c.tipo === "sim_nao" ? (
                    <Select value={v === true ? "sim" : v === false ? "nao" : String(v ?? "")} onChange={(e) => on(e.target.value)} placeholder="Selecione" options={[{ value: "sim", label: "Sim" }, { value: "nao", label: "Não" }]} />
                  ) : c.tipo === "numero" ? (
                    <EntradaNumeroExtra valor={v} onChange={on} />
                  ) : (
                    <Input type={c.tipo === "data" ? "date" : "text"} value={v === undefined ? "" : String(v)} onChange={(e) => on(c.tipo === "cnpj" ? limparCNPJ(e.target.value) : e.target.value)} />
                  )}
                </Field>
              );
            })}
          </div>
        )}
      </section>
  );
  const secAnexos = rota !== "transportadoras" && (
      <section className="fsec" id="s-anexos" {...de("anexos")}>
        <header>
          <h2>{rota === "clientes" ? "Foto e anexos" : "Anexos"}</h2>
          <p>{rota === "clientes" ? "Foto JPG, PNG ou GIF até 5 MB. " : ""}Anexos até 5 MB cada.</p>
        </header>
        <FotoArquivos
          foto={rota === "clientes" ? { previa: fotoPrevia, rotulo: foto ? "Alterar foto" : id && existente.data?.foto_id ? "Foto salva · alterar" : "Foto", escolher: setFoto } : undefined}
          arquivos={{ dica: id ? "Os já enviados ficam na ficha." : "Os arquivos são enviados ao salvar.", pendentes, mudar: setPendentes }}
        />
      </section>
  );
  const secObservacoes = (
    <section className="fsec" id="s-obs" {...de("anexos")}>
      <header>
        <h2>Observações</h2>
        <p>Visível apenas para a sua equipe.</p>
      </header>
      <textarea rows={4} value={f.observacoes ?? ""} onChange={(e) => set("observacoes", e.target.value)} placeholder="Ex.: entregar apenas pela manhã" aria-label="Observações" />
      {rota === "clientes" && (
        <label className="f" style={{ marginTop: 12 }}>
          <span>Aviso na venda</span>
          <textarea rows={2} maxLength={300} value={f.aviso_venda ?? ""} onChange={(e) => set("aviso_venda", e.target.value)} placeholder="Ex.: cliente com pendência no financeiro" aria-label="Aviso na venda" />
          <small className="hint">Aparece ao selecionar o cliente num orçamento ou venda. Apenas avisa, sem bloquear.</small>
        </label>
      )}
    </section>
  );
  const corpo = (
    <>
      {secDados}
      {secEnderecos}
      {secContatos}
      {secCredito}
      {secVenda}
      {secPagamento}
      {secCompras}
      {secExtras}
      {secAnexos}
      {secObservacoes}
    </>
  );

  const etapaDocumento = (irAosDados: () => void) => (
        <EtapaDocumento
          rota={rota}
          f={f}
          semDoc={semDoc}
          erro={err("documento")}
          duplicado={duplicado}
          duplicadoSegue={embutido?.documentoRepetidoSegue}
          consultando={consultando}
          conferencia={conferencia}
          alfa={alfa}
          setAlfa={setAlfa}
          onDocumento={setDocumento}
          onTipo={alterarTipo}
          onSemDoc={(v) => {
            setSemDoc(v);
            if (!v) return;
            consulta.digitou("");
            desfazerConsulta();
            setF((x) => ({ ...x, documento: "" }));
          }}
          onEstrangeiro={() => {
            setSemDoc(true);
            desfazerConsulta();
            setF((x) => ({ ...x, tipo_pessoa: "EX", orgao_publico: x.orgao_publico === undefined ? undefined : false, documento: x.tipo_pessoa === "EX" ? x.documento : "" }));
            irAosDados();
          }}
          consulta={f.tipo_pessoa === "PJ" && <CnpjStatus estado={estadoCnpj} onBuscarDeNovo={() => consulta.consultar(f.documento ?? "")} />}
          onUsar={embutido && !embutido.salvar && duplicado ? () => void usarCadastro(duplicado.id) : undefined}
          onOutroDocumento={() => {
            desfazerConsulta();
            setDocumento("");
            setTimeout(() => document.querySelector<HTMLElement>("[data-testid=etapa-documento]")?.focus(), 0);
          }}
        />
  );
  const notasCnpj = (
    <>
            {buscando && (
              <div className="asst-note info" role="status">
                <Spinner label="Buscando" />
                <div>Buscando os dados do CNPJ na Receita…</div>
              </div>
            )}
            {cnpjAviso && (
              <div className="asst-note warn" role="status">
                <Warning />
                <div>
                  <div data-testid="cnpj-aviso">{cnpjAviso}</div>
                  <div className="acts">
                    <button type="button" className="btn" onClick={() => consulta.consultar(f.documento ?? "")}>Buscar novamente</button>
                  </div>
                </div>
              </div>
            )}
    </>
  );
  const revisaoDe = (etapasVisiveis: string[], onEditar: (id: string) => void) => (
    <RevisaoPessoa rota={rota} f={f} foto={foto} anexos={pendentes} extras={extras.data ?? []} vendedor={(vendedores.data ?? []).find((v) => v.value === f.vendedor_id)?.label} semDoc={semDoc} etapasVisiveis={etapasVisiveis} onEditar={onEditar} />
  );
  // ao deixar o passo do documento: consulta o CNPJ ou desfaz o que uma consulta anterior preencheu
  const aoSairDoDocumento = () => {
    if (!semDoc && f.tipo_pessoa === "PJ") consulta.digitou(f.documento ?? "");
    else desfazerConsulta();
  };

  if (noCelular) {
    const documentoOk = semDoc || (documentoValido(f.documento) && !duplicado && !consultando);
    return (
      <Suspense fallback={<Spinner />}>
        <FormCelular
          key={rodada}
          rota={rota}
          id={id}
          nome={existente.data?.nome}
          etapas={emEtapas}
          secoes={{
            dados: secDados,
            enderecos: secEnderecos,
            contatos: secContatos,
            condicoes: <>{secCredito}{secVenda}{secPagamento}{secCompras}</>,
            complementos: <>{secExtras}{secAnexos}{secObservacoes}</>,
          }}
          documento={etapaDocumento}
          orientacaoDocumento={semDoc ? undefined : et.visiveis.find((e) => e.id === "documento")}
          faltaDocumento={documentoOk ? null : { texto: duplicado ? "Documento já cadastrado" : "Informe o CPF ou o CNPJ", ir: () => document.querySelector<HTMLElement>("[data-testid=etapa-documento]")?.focus() }}
          faltaNome={!f.nome?.trim()}
          aoSairDoDocumento={aoSairDoDocumento}
          cabecalhoDados={(alterar) => (
            <div className={`asst-etapa${buscando ? " asst-buscando" : ""}`} aria-busy={buscando}>
              {notasCnpj}
              <DocumentoEscolhido f={f} semDoc={semDoc} onAlterar={alterar} />
            </div>
          )}
          revisao={(ir) => revisaoDe(["documento", "dados", "endereco", "contato", ...(rota === "transportadoras" ? [] : ["credito"]), "anexos"], ir)}
          irAoErro={irAoErroCelular}
          salvar={(eNovo) => void salvar(eNovo)}
          salvando={salvando}
          saida={saida}
          erros={erros}
          aoVoltar={voltarDoFormulario}
          antesDeSair={antesDeSair}
          irCompleto={emEtapas ? irCompleto : undefined}
          irEtapas={!id && !emEtapas && ROTAS_EM_ETAPAS.includes(rota) ? voltarEtapas : undefined}
        />
      </Suspense>
    );
  }

  if (emEtapas) {
    const visiveis = et.visiveis.map((e) => e.id);
    return (
      <>
      {saida.node}
      <Assistente
        titulo={`Nov${cfg.artigo} ${cfg.nome}`}
        et={et}
        onCompleto={embutido ? undefined : irCompleto}
        sujo={sujoNovo}
        descartar={embutido?.descartar}
        onFechar={() => { if (embutido) return embutido.aoFechar(); saida.liberar(); void nav({ to: `/cadastros/${rota}` }); }}
        aoAvancar={(de) => {
          if (de.id === "documento") aoSairDoDocumento();
        }}
        salvar={() => salvar()}
        salvarNovo={embutido ? undefined : () => salvar(true)}
        salvando={salvando}
        rotuloSalvar={`Salvar ${cfg.nome}`}
        revisao={{
          id: "revisao",
          conteudo: revisaoDe(visiveis, et.irPara),
        }}
      >
        {etapaDocumento(() => et.irPara("dados"))}
        <div className={buscando ? "asst-buscando" : undefined} aria-busy={buscando}>
          <div className="asst-etapa" data-etapa="dados">
            {notasCnpj}
            <DocumentoEscolhido f={f} semDoc={semDoc} onAlterar={() => et.irPara("documento")} />
          </div>
          {corpo}
        </div>
      </Assistente>
      </>
    );
  }

  return (
    <section className="view-form">
      {saida.node}
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to={id ? `/cadastros/${rota}/${id}` : `/cadastros/${rota}`} className="back">
              <ArrowLeft className="ic sm" /> {id ? existente.data?.nome : cfg.titulo}
            </Link>
          </div>
          <h1>{id ? `Editar ${cfg.nome}` : `Nov${cfg.artigo} ${cfg.nome}`}</h1>
        </div>
        {!id && ROTAS_EM_ETAPAS.includes(rota) && (
          <button className="btn ghost" type="button" onClick={voltarEtapas} style={{ marginLeft: "auto" }}>
            <ListChecks className="ic" /> Usar o passo a passo
          </button>
        )}
      </div>

      <div className="form-layout">
        <nav className="form-nav reveal" aria-label="Seções">
          {secoes.map(([s, l, n]) => (
            <a key={s} {...linkSecao(s)} className={secao === s ? "on" : ""}>
              {l} {n !== undefined && <Num n={n} className="count" />}
            </a>
          ))}
        </nav>

        <div className="form-body">{corpo}</div>
      </div>

      <div className="savebar">
        <span className="muted">{Object.keys(erros).length ? <span style={{ color: "var(--danger)" }}>Confira os campos destacados</span> : id ? `Editando #${existente.data?.codigo}` : "Preencha e salve"}</span>
        <div className="actions">
          <Link to={id ? `/cadastros/${rota}/${id}` : `/cadastros/${rota}`} className="btn ghost">
            Cancelar
          </Link>
          {!id && (
            <button className="btn" onClick={() => salvar(true)} disabled={salvando}>
              Salvar e novo
            </button>
          )}
          <button className="btn primary" onClick={() => salvar()} disabled={salvando} data-testid="salvar">
            {salvando ? "Salvando…" : `Salvar ${cfg.nome}`} <span className="kbd">Ctrl S</span>
          </button>
        </div>
      </div>
    </section>
  );

  function situacaoVendedor() {
    return (
      <>
        <Field label="Situação">
          <Select value={f.ativo === false ? "false" : "true"} onChange={(e) => set("ativo", e.target.value === "true")} options={[{ value: "true", label: "Ativo" }, { value: "false", label: "Inativo" }]} />
        </Field>
        {rota !== "transportadoras" && (
          <Field label="Vendedor / responsável">
            <SelectBusca value={f.vendedor_id ?? ""} onChange={(e) => { setVendedorEditado(true); set("vendedor_id", e.target.value || undefined); }} placeholder="Nenhum" options={vendedores.data ?? []} />
            <ErroOpcoes q={vendedores} oque={OQUE.vendedores} />
          </Field>
        )}
      </>
    );
  }
}

