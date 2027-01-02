import { Buildings, Camera, CheckCircle, ClipboardText, Globe, IdentificationCard, Info, MapPin, Phone, Warning, Wallet, XCircle, User } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { docAlfa, formatDoc, limparCNPJ, maskCEP, maskCNPJ, maskCPF, validarCNPJ, validarCPF } from "../../lib/format";
import { n2 } from "../../lib/numeros";
import { api } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { fmtDiaISO } from "../../lib/datas";
import type { Etapa } from "../../ui/Assistente";
import { Spinner } from "../../ui/ui";
import { textoExtra } from "./FiltroCampoExtra";
import { ErroOpcoes, type ConsultaComErro } from "../../ui/ErroCarregar";
import type { TipoPessoaRota } from "./comum";
import { PAPEIS } from "./comum";
import type { Form } from "./PessoaForm";
import { radiosTeclado } from "../../ui/useAbasTeclado";

type Papel = (typeof PAPEIS)[TipoPessoaRota];

const ehCnpj = (d: string) => d.length > 11 || /[A-Z]/.test(d);

/** Documento do passo 1: CPF (11 dígitos) ou CNPJ (14, numérico ou alfanumérico) com os dígitos conferidos. */
export const documentoValido = (doc?: string) => {
  const d = docAlfa(doc);
  return d.length === 11 ? validarCPF(d) : d.length === 14 ? validarCNPJ(d) : false;
};

/** Já existe cadastro com este documento neste papel? Usa a busca da lista (`q`), sem endpoint novo. */
export function useDuplicidade(rota: TipoPessoaRota, documento: string | undefined, ativo: boolean) {
  const d = docAlfa(documento);
  const consultar = ativo && documentoValido(d);
  // erro-silencioso: o gancho devolve a consulta em `conferencia` e a EtapaDocumento trata o erro com ErroOpcoes («Tentar de novo»)
  const q = useQuery({
    queryKey: [rota, "duplicidade", d],
    enabled: consultar,
    staleTime: 0,
    queryFn: () => api.call(api.client.GET(`/${rota}` as "/clientes", { params: { query: { q: d, per_page: 5 } as never } })),
  });
  const achado = consultar ? q.data?.items.find((p) => docAlfa(p.documento) === d) : undefined;
  // `conferencia`: a busca falhou (TD-ERRO-LISTAS-e) e a etapa avisa com «Tentar de novo»; sem isto o documento parecia sem cadastro
  return { duplicado: achado ? { id: achado.id, nome: achado.nome } : undefined, consultando: consultar && q.isFetching, conferencia: q };
}

type Ctx = {
  rota: TipoPessoaRota;
  papel: Papel;
  f: Form;
  semDoc: boolean;
  duplicado: boolean;
  consultando: boolean;
  nExtras: number;
  foto: File | null;
  nAnexos: number;
};

/** As etapas do passo a passo. Fornecedor e transportadora (E-02) usam as mesmas, e as vazias somem sozinhas. */
export function etapasPessoa(c: Ctx): Etapa[] {
  const { papel, f, rota } = c;
  const quem = `${papel.artigo === "a" ? "da" : "do"} ${papel.nome}`;
  const t = (s: string | undefined) => !!s?.trim();
  const temEndereco = f.enderecos.some((e) => t(e.cep) || t(e.logradouro) || t(e.cidade));
  const temContato = [f.email, f.telefone, f.celular, f.site, f.fax].some(t) || f.contatos.some((x) => t(x.valor));
  const temCredito = t(String(f.limite_credito ?? "")) || !!f.permite_exceder_limite || Object.values(f.campos_extras ?? {}).some((v) => t(String(v ?? "")));
  const temAnexos = !!c.foto || c.nAnexos > 0 || t(f.observacoes);
  return [
    {
      id: "documento",
      titulo: "Documento",
      cabecalho: "CPF ou CNPJ",
      icone: <IdentificationCard />,
      texto: `Para continuar, informe o CPF ou o CNPJ ${quem}. Com o CNPJ, os dados são consultados na Receita e preenchem o cadastro; é possível alterar depois.`,
      dicas: [
        { icone: <Info />, texto: "CNPJ com letras (novo formato)? Use a tecla ABC no campo." },
        { icone: <Info />, texto: "Sem documento agora? Use “Continuar sem documento”." },
      ],
      valida: () => c.semDoc || (documentoValido(f.documento) && !c.duplicado && !c.consultando),
    },
    {
      id: "dados",
      titulo: "Dados",
      cabecalho: "Confira os dados",
      icone: <Buildings />,
      texto: "Os campos preenchidos vieram da consulta e podem ser alterados. Apenas o nome é obrigatório.",
      dicas: [{ icone: <Info />, texto: "O vendedor responsável aparece nas vendas deste cadastro." }],
    },
    {
      id: "endereco",
      titulo: "Endereço",
      icone: <MapPin />,
      texto: "Informe o CEP para preencher o restante do endereço. O endereço principal é o usado nas notas fiscais.",
      opcional: true,
      vazia: () => !temEndereco,
    },
    {
      id: "contato",
      titulo: "Contato",
      icone: <Phone />,
      texto: `E-mail e telefones ${quem}, mais outros canais como WhatsApp ou o e-mail do financeiro.`,
      opcional: true,
      vazia: () => !temContato,
    },
    {
      id: "credito",
      titulo: rota === "clientes" ? "Crédito e extras" : "Campos extras",
      icone: <Wallet />,
      texto: rota === "clientes" ? "Limite de crédito e os campos extras configurados pela sua empresa. Deixe em branco para não limitar." : "Campos extras configurados pela sua empresa.",
      opcional: true,
      vazia: () => !temCredito,
      visivel: () => rota !== "transportadoras",
    },
    {
      id: "anexos",
      titulo: rota === "transportadoras" ? "Observações" : rota === "clientes" ? "Foto e anexos" : "Anexos",
      icone: <Camera />,
      texto: rota === "clientes" ? "Foto, arquivos e observações visíveis apenas para a sua equipe. Os arquivos são enviados ao salvar." : "Arquivos e observações visíveis apenas para a sua equipe. Os arquivos são enviados ao salvar.",
      opcional: true,
      vazia: () => !temAnexos,
    },
    {
      id: "revisao",
      titulo: "Revisão",
      icone: <ClipboardText />,
      texto: "Confira o resumo. Use Editar para retornar a um bloco; nada é salvo até você confirmar.",
    },
  ];
}

const TIPOS = [
  ["PF", "Pessoa física", "CPF", User],
  ["PJ", "Pessoa jurídica", "CNPJ", Buildings],
  ["EX", "Estrangeiro", "Documento estrangeiro", Globe],
] as const;

type DocProps = {
  rota: TipoPessoaRota;
  f: Form;
  semDoc: boolean;
  erro?: string;
  duplicado?: { id: string; nome: string };
  /** A repetição não para aqui: a pessoa decide depois de salvar (o cadastro corrigido na fila do Modo vendedor). */
  duplicadoSegue?: boolean;
  consultando: boolean;
  conferencia?: ConsultaComErro;
  alfa: boolean;
  setAlfa: (v: boolean) => void;
  onDocumento: (doc: string) => void;
  onTipo: (t: Form["tipo_pessoa"]) => void;
  onSemDoc: (v: boolean) => void;
  onEstrangeiro: () => void;
  onOutroDocumento: () => void;
  /** O andamento da consulta do CNPJ (CNPJ-62). */
  consulta?: ReactNode;
  /** Dentro de outra tela: escolhe o cadastro que já existe, em vez de abri-lo. */
  onUsar?: () => void;
};

/** Etapa 1: campo único do documento; grava no mesmo `documento` e `tipo_pessoa` do formulário. */
export function EtapaDocumento({ rota, f, semDoc, erro, duplicado, duplicadoSegue, consultando, conferencia, alfa, setAlfa, onDocumento, onTipo, onSemDoc, onEstrangeiro, onOutroDocumento, consulta, onUsar }: DocProps) {
  const papel = PAPEIS[rota];
  const celular = useModoUI() === "celular"; // o exemplo longo sai cortado em 390 e 360 px
  const d = docAlfa(f.documento);
  const cnpj = ehCnpj(d);
  const valido = documentoValido(d);
  let status: { tipo: "ok" | "bad" | ""; msg: string };
  if (erro) status = { tipo: "bad", msg: erro };
  else if (!d) status = { tipo: "", msg: "Informe o CPF ou o CNPJ." };
  else if (d.length === 11 && !cnpj && !valido) status = { tipo: "bad", msg: "CPF inválido. Confira os números." };
  else if (d.length === 14 && !valido) status = { tipo: "bad", msg: "CNPJ inválido. Confira os números." };
  else if (valido) status = { tipo: "ok", msg: d.length === 11 ? "CPF válido." : "CNPJ válido." };
  else if (d.length < 11) status = { tipo: "", msg: `${d.length} de 11 dígitos (CPF) ou 14 caracteres (CNPJ).` };
  else status = { tipo: "", msg: `CNPJ: ${d.length} de 14 caracteres.` };

  return (
    <div className="asst-etapa" data-etapa="documento">
      {semDoc ? (
        <>
          <div className="asst-note info">
            <Info />
            <div>
              <b>Sem documento.</b> O cadastro fica sem CPF/CNPJ e não pode ser usado para emitir nota fiscal até que o documento seja informado. Selecione o tipo de pessoa.
            </div>
          </div>
          <div className="type-pick" role="radiogroup" aria-label={`Tipo de ${papel.nome}`} {...radiosTeclado(true)}>
            {TIPOS.map(([v, l, s, Ic]) => (
              <button key={v} type="button" role="radio" aria-checked={f.tipo_pessoa === v} onClick={() => onTipo(v)}>
                <Ic className="ic" />
                <b>{l}</b>
                <small>{s}</small>
              </button>
            ))}
          </div>
          <div className="asst-alt">
            <button type="button" className="asst-lnk" onClick={() => onSemDoc(false)}>
              Digitar o documento
            </button>
          </div>
        </>
      ) : (
        <>
          <label className={`asst-docin ${status.tipo === "bad" ? "err" : ""}`}>
            <span className="asst-sr">CPF ou CNPJ</span>
            <input
              className="mono"
              value={cnpj ? maskCNPJ(d) : maskCPF(d)}
              onChange={(e) => onDocumento(limparCNPJ(e.target.value))}
              placeholder={celular ? "CPF ou CNPJ" : "000.000.000-00 ou 00.000.000/0000-00"}
              inputMode={alfa ? "text" : "numeric"}
              autoComplete="off"
              autoCapitalize="characters"
              spellCheck={false}
              data-autofocus
              data-testid="etapa-documento"
              aria-label="CPF ou CNPJ"
              aria-invalid={status.tipo === "bad"}
            />
            <button type="button" className="abc" aria-pressed={alfa} onClick={() => setAlfa(!alfa)} aria-label="Teclado com letras para CNPJ alfanumérico">
              {alfa ? "123" : "ABC"}
            </button>
          </label>
          <p className={`asst-dstat ${status.tipo}`} role="status" data-testid="etapa-documento-status">
            {consultando ? <Spinner label="Conferindo" /> : status.tipo === "ok" ? <CheckCircle weight="fill" /> : status.tipo === "bad" ? <XCircle weight="fill" /> : null}
            {consultando ? "Conferindo se já existe cadastro…" : status.msg}
          </p>
          {valido && cnpj && consulta}
          {conferencia && valido && <ErroOpcoes q={conferencia} oque="a conferência de cadastro com este documento" />}
          {duplicado && (
            <div className="asst-note warn" data-testid="etapa-duplicado">
              <Warning />
              <div>
                <b>Já existe {papel.nome} com este documento:</b> {duplicado.nome}.
                {duplicadoSegue && " Siga e salve a correção: depois é possível vincular os pedidos ao cadastro existente."}
                <div className="acts">
                  {!duplicadoSegue && (onUsar ? (
                    <button type="button" className="btn" onClick={onUsar}>
                      Usar este cadastro
                    </button>
                  ) : (
                    <Link to={`/cadastros/${rota}/${duplicado.id}`} className="btn">
                      Abrir cadastro existente
                    </Link>
                  ))}
                  <button type="button" className="btn ghost" onClick={onOutroDocumento}>
                    Usar outro documento
                  </button>
                </div>
              </div>
            </div>
          )}
          <div className="asst-alt">
            <button type="button" className="asst-lnk" onClick={onEstrangeiro}>
              Pessoa estrangeira
            </button>
            <button type="button" className="asst-lnk" onClick={() => onSemDoc(true)}>
              Continuar sem documento
            </button>
          </div>
        </>
      )}
    </div>
  );
}

/** Etapa Dados: o documento escolhido no passo 1, com atalho para alterá-lo. */
export function DocumentoEscolhido({ f, semDoc, onAlterar }: { f: Form; semDoc: boolean; onAlterar: () => void }) {
  if (f.tipo_pessoa === "EX") return null;
  const tipo = TIPOS.find((x) => x[0] === f.tipo_pessoa);
  const Ic = tipo?.[3];
  return (
    <div className="asst-idrow" data-etapa="dados">
      {Ic && <Ic className="ic" />}
      <div>
        <b>{semDoc || !f.documento ? "Sem documento" : f.tipo_pessoa === "PF" ? "CPF" : "CNPJ"}</b>
        <small>{semDoc || !f.documento ? tipo?.[1] : formatDoc(f.documento)}</small>
      </div>
      <button type="button" className="asst-lnk" onClick={onAlterar}>
        Alterar
      </button>
    </div>
  );
}

const rotuloTipo = { PF: "Pessoa física", PJ: "Pessoa jurídica", EX: "Estrangeiro" } as const;
const contribuinte: Record<string, string> = { "1": "Contribuinte ICMS", "2": "Contribuinte isento", "9": "Não contribuinte" };

export function Bloco({ titulo, etapa, onEditar, linhas }: { titulo: string; etapa: string; onEditar: (id: string) => void; linhas: [string, ReactNode][] }) {
  const cheias = linhas.filter(([, v]) => v !== undefined && v !== null && v !== "" && v !== false);
  return (
    <section className="asst-rv" data-testid={`revisao-${etapa}`}>
      <header>
        {titulo}
        <button type="button" className="asst-lnk" onClick={() => onEditar(etapa)} aria-label={`Editar ${titulo}`}>
          Editar
        </button>
      </header>
      {cheias.length === 0 ? (
        <p className="vazio">Nenhum dado preenchido.</p>
      ) : (
        <dl>
          {cheias.map(([k, v]) => (
            <div key={k} style={{ display: "contents" }}>
              <dt>{k}</dt>
              <dd>{v}</dd>
            </div>
          ))}
        </dl>
      )}
    </section>
  );
}

type RevProps = {
  rota: TipoPessoaRota;
  f: Form;
  foto: File | null;
  anexos: File[];
  extras: { id: string; nome: string }[];
  vendedor?: string;
  semDoc: boolean;
  etapasVisiveis: string[];
  onEditar: (id: string) => void;
};

/** Última etapa: resumo somente leitura de `f`, por bloco, com "Editar". */
export function RevisaoPessoa({ rota, f, foto, anexos, extras, vendedor, semDoc, etapasVisiveis, onEditar }: RevProps) {
  const pj = f.tipo_pessoa === "PJ";
  const tem = (id: string) => etapasVisiveis.includes(id);
  const ends = f.enderecos.filter((e) => e.cep || e.logradouro || e.cidade);
  const conts = f.contatos.filter((c) => c.valor);
  const extrasPreenchidos = extras.filter((x) => (f.campos_extras ?? {})[x.id] !== undefined && String((f.campos_extras ?? {})[x.id]) !== "");
  return (
    <div className="asst-etapa" data-testid="revisao">
      <Bloco titulo="Documento" etapa="documento" onEditar={onEditar} linhas={[["Tipo", rotuloTipo[f.tipo_pessoa as keyof typeof rotuloTipo]], [f.tipo_pessoa === "PF" ? "CPF" : f.tipo_pessoa === "PJ" ? "CNPJ" : "Documento", f.tipo_pessoa === "EX" ? f.documento : semDoc || !f.documento ? "Sem documento" : formatDoc(f.documento)]]} />
      <Bloco
        titulo="Dados"
        etapa="dados"
        onEditar={onEditar}
        linhas={[
          pj ? ["Razão social", f.razao_social] : ["Razão social", ""],
          [pj ? "Nome fantasia" : "Nome", f.nome],
          ["Inscrição estadual", f.ie_isento ? "Isento" : f.ie],
          ["Contribuinte", contribuinte[String(f.tipo_contribuinte ?? "")]],
          ["Inscrição municipal", f.im],
          ["SUFRAMA", f.suframa],
          ["Responsável", f.responsavel],
          ["RG", f.rg],
          ["Nascimento", fmtDiaISO(f.data_nascimento)],
          ["País", f.pais],
          ["Situação", f.ativo === false ? "Inativo" : "Ativo"],
          ["Vendedor", vendedor],
        ]}
      />
      <Bloco
        titulo="Endereço"
        etapa="endereco"
        onEditar={onEditar}
        linhas={ends.map((e, i) => [e.principal ? "Principal" : `Endereço ${i + 1}`, [[e.logradouro, e.numero].filter(Boolean).join(", "), e.bairro, [e.cidade, e.uf].filter(Boolean).join("/"), maskCEP(e.cep ?? "")].filter(Boolean).join(" · ")] as [string, ReactNode])}
      />
      <Bloco
        titulo="Contato"
        etapa="contato"
        onEditar={onEditar}
        linhas={[["E-mail", f.email], [rota === "clientes" ? "Telefone comercial" : "Telefone", f.telefone], ["Celular", f.celular], ["Site", f.site], ["FAX", f.fax], ...conts.map((c, i) => [c.nome || `Contato ${i + 1}`, c.valor] as [string, ReactNode])]}
      />
      {tem("credito") && (
        <Bloco
          titulo={rota === "clientes" ? "Crédito e extras" : "Campos extras"}
          etapa="credito"
          onEditar={onEditar}
          linhas={[
            ...(rota === "clientes" ? ([["Limite de crédito", f.limite_credito ? `R$ ${n2(f.limite_credito)}` : ""], ["Pode exceder o limite", f.permite_exceder_limite ? "Sim" : ""]] as [string, ReactNode][]) : []),
            ...extrasPreenchidos.map((x) => [x.nome, textoExtra((f.campos_extras ?? {})[x.id])] as [string, ReactNode]),
          ]}
        />
      )}
      <Bloco titulo={rota === "clientes" ? "Foto e anexos" : "Anexos e observações"} etapa="anexos" onEditar={onEditar} linhas={[["Foto", foto?.name], ["Anexos", anexos.map((a) => a.name).join(", ")], ["Observações", f.observacoes]]} />
    </div>
  );
}
