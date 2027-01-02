import { digits, limparCNPJ, validarCNPJ, validarCPF } from "./format.ts";

/**
 * «O campo que se preenche sozinho» (CNPJ-62): a parte pura, sem React nem API, para o teste unitário rodar no Node. Serve ao CNPJ e ao CEP, no ERP
 * e no console: quem digita ou cola o número completo dispara a consulta uma vez, a resposta que outra superou é ignorada e o mesmo número não
 * é consultado de novo. `preencher` é a regra de nunca escrever por cima do que a pessoa digitou. O gancho React é o `useAutoConsulta`.
 */

/** O CNPJ (numérico ou alfanumérico) só quando está completo e com os dígitos certos; senão, `null`. */
export const cnpjCompleto = (texto: string): string | null => (validarCNPJ(texto) ? limparCNPJ(texto) : null);

/** O CEP (só dígitos) quando tem os 8 números; senão, `null`. */
export const cepCompleto = (texto: string): string | null => {
  const d = digits(texto);
  return d.length === 8 ? d : null;
};

/**
 * O documento que preencheu a tela saiu: o campo foi esvaziado, ou tem outro documento inteiro (14 caracteres, ou um CPF). Apagar e redigitar o
 * fim do mesmo número não conta.
 */
export function documentoSaiu(de: string, texto: string): boolean {
  const t = limparCNPJ(texto);
  if (!t) return true;
  const inteiro = t.length === 14 || (/^\d{11}$/.test(t) && validarCPF(t));
  return inteiro && !de.startsWith(t);
}

/** O mesmo para o CEP: esvaziado, ou outro CEP inteiro. */
export function cepSaiu(de: string, texto: string): boolean {
  const d = digits(texto);
  return !d || (d.length === 8 && d !== digits(de));
}

export type EstadoConsulta<T> =
  | { fase: "ocioso" }
  | { fase: "buscando" }
  | { fase: "achou"; dados: T }
  | { fase: "falha"; erro: unknown };

export type OpcoesAutoConsulta<T> = {
  completo: (texto: string) => string | null;
  buscar: (chave: string) => Promise<T>;
  aoAchar?: (dados: T, chave: string, campo: string) => void;
  aoFalhar?: (erro: unknown, chave: string, campo: string) => void;
  /** Valor que o registro aberto já tem: digitá-lo de novo não consulta. */
  conhecido?: () => string | undefined;
  /** Quando o número que preencheu a tela saiu do campo (`documentoSaiu`, `cepSaiu`); então `aoSair` desfaz o que ele tinha escrito. */
  saiu?: (de: string, texto: string) => boolean;
  aoSair?: (campo: string, de: string) => void;
  /** Avisa que o estado mudou (o gancho redesenha a tela). */
  aoMudar?: () => void;
};

/**
 * Controle da consulta automática. Cada `campo` (um endereço da lista, por exemplo) tem a sua ordem: a resposta de um número que a pessoa já
 * trocou não preenche nada.
 */
export function criarAutoConsulta<T>(o: OpcoesAutoConsulta<T>) {
  const atual = new Map<string, string | null>(); // o número completo que está em cada campo
  const resultado = new Map<string, { chave: string; estado: EstadoConsulta<T> }>();
  const cache = new Map<string, T>();
  const emVoo = new Set<string>();
  const dono = new Map<string, string>(); // o número que escreveu o que está na tela, por campo
  const assumidos = new Map<string, string>(); // o número cujos dados já estavam nos campos (cadastro), sem consulta

  const mudou = () => o.aoMudar?.();
  const guardar = (campo: string, chave: string, estado: EstadoConsulta<T>) => {
    resultado.set(campo, { chave, estado });
    mudou();
  };
  const aplicar = (campo: string, chave: string, dados: T) => {
    dono.set(campo, chave);
    assumidos.delete(campo);
    guardar(campo, chave, { fase: "achou", dados });
    o.aoAchar?.(dados, chave, campo);
  };

  const executar = async (campo: string, chave: string) => {
    const pedido = `${campo}|${chave}`;
    guardar(campo, chave, { fase: "buscando" });
    if (emVoo.has(pedido)) return; // voltou a um número que ainda está a caminho: a resposta dele vale
    emVoo.add(pedido);
    try {
      const dados = await o.buscar(chave);
      cache.set(chave, dados);
      emVoo.delete(pedido);
      if (atual.get(campo) === chave) aplicar(campo, chave, dados);
      else mudou();
    } catch (erro) {
      emVoo.delete(pedido);
      if (atual.get(campo) === chave) {
        guardar(campo, chave, { fase: "falha", erro });
        o.aoFalhar?.(erro, chave, campo);
      } else mudou();
    }
  };

  return {
    /** Chame a cada tecla ou colagem. Consulta uma vez, quando o número fica completo. */
    digitou(texto: string, campo = "") {
      const de = dono.get(campo);
      if (de !== undefined && o.saiu?.(de, texto)) {
        dono.delete(campo);
        assumidos.delete(campo);
        o.aoSair?.(campo, de);
      }
      const chave = o.completo(texto);
      if (chave === (atual.get(campo) ?? null)) return;
      atual.set(campo, chave);
      mudou();
      if (!chave) return;
      const conhecido = o.conhecido?.();
      if (conhecido && o.completo(conhecido) === chave) return;
      // o cadastro escolhido já está nos campos (apagou o fim do número e redigitou): a consulta não escreve por cima dele
      if (assumidos.get(campo) === chave) return;
      if (cache.has(chave)) aplicar(campo, chave, cache.get(chave)!);
      else void executar(campo, chave);
    },
    /** Os campos já trazem o que este número tem (cadastro escolhido, ou gravado): digitá-lo não consulta, e trocá-lo desfaz. */
    assumir(texto: string, campo = "") {
      const de = limparCNPJ(texto);
      if (!de) return;
      dono.set(campo, de);
      assumidos.set(campo, de);
      atual.set(campo, o.completo(texto));
    },
    /** «Buscar de novo» e os botões «Buscar»: consulta mesmo que já tenha consultado. `false` se o número não está completo. */
    consultar(texto: string, campo = "") {
      const chave = o.completo(texto);
      if (!chave) return false;
      atual.set(campo, chave);
      cache.delete(chave);
      void executar(campo, chave);
      return true;
    },
    /** O que mostrar para o que está no campo agora. */
    estado(texto: string, campo = ""): EstadoConsulta<T> {
      const chave = o.completo(texto);
      const r = resultado.get(campo);
      return chave && r?.chave === chave ? r.estado : { fase: "ocioso" };
    },
    /** Zera um campo (formulário limpo para o próximo). A resposta que estiver a caminho é ignorada. */
    esquecer(campo = "") {
      atual.delete(campo);
      resultado.delete(campo);
      dono.delete(campo);
      assumidos.delete(campo);
      mudou();
    },
  };
}

export type AutoConsulta<T> = ReturnType<typeof criarAutoConsulta<T>>;

/* ---------- Nunca escrever por cima do que a pessoa digitou ---------- */

/** Um bloco de campos que anda junto (o endereço): se uma âncora foi digitada e diz outra coisa, o bloco inteiro fica como está. */
export type GrupoCampos = { campos: string[]; ancoras: string[] };

export const BLOCO_ENDERECO: GrupoCampos = {
  campos: ["cep", "logradouro", "numero", "complemento", "bairro", "cidade", "uf", "codigo_municipio", "codigo_ibge"],
  ancoras: ["cep", "logradouro", "cidade", "uf"],
};

type Campos = Record<string, unknown>;
const DO_ENDERECO = BLOCO_ENDERECO.campos.filter((k) => k !== "cep");
const vazio = (v: unknown) => v === undefined || v === null || v === "";
const semAcento = (v: unknown) => String(v).trim().toLowerCase().normalize("NFD").replace(/\p{Diacritic}/gu, "");
const igual = (a: unknown, b: unknown, campo: string) => (campo === "cep" ? digits(String(a)) === digits(String(b)) : semAcento(a) === semAcento(b));
/** O mesmo texto, sem olhar acento, caixa e espaço nas pontas. */
export const mesmoTexto = (a: unknown, b: unknown) => semAcento(a) === semAcento(b);

/**
 * O que uma consulta pode mudar no formulário: só campo vazio ou o que a consulta anterior preencheu (e ninguém mexeu). Devolve as `mudancas`
 * (aplique com `{ ...atual, ...mudancas }`) e a nova `anterior`, para a próxima consulta saber o que é dela. Dado da consulta anterior que a
 * nova não traz é apagado: era de outra empresa ou de outro CEP.
 */
export function preencher(atual: Campos, novo: Campos, anterior: Campos = {}, grupos: GrupoCampos[] = []): { mudancas: Campos; anterior: Campos } {
  const livre = (k: string) => vazio(atual[k]) || (!vazio(anterior[k]) && atual[k] === anterior[k]);
  const parados = new Set<string>();
  for (const g of grupos) {
    if (g.ancoras.some((k) => !livre(k) && !vazio(novo[k]) && !igual(atual[k], novo[k], k))) g.campos.forEach((k) => parados.add(k));
  }
  const mudancas: Campos = {};
  const prox: Campos = { ...anterior };
  for (const k of new Set([...Object.keys(novo), ...Object.keys(anterior)])) {
    if (parados.has(k) || !livre(k)) continue;
    if (!vazio(novo[k])) {
      mudancas[k] = novo[k];
      prox[k] = novo[k];
    } else if (!vazio(atual[k])) {
      mudancas[k] = "";
      prox[k] = "";
    }
  }
  return { mudancas, anterior: prox };
}

/** O que a consulta do CEP sabe de um endereço. */
export type EnderecoDoCEP = { logradouro?: string; bairro?: string; cidade?: string; uf?: string; complemento?: string; codigo_ibge?: string };

/**
 * `preencher` para o CEP: mexe só nos campos de endereço que o formulário tem (`atual`). Rua outra leva junto o número e o complemento que uma
 * consulta tinha posto (eram do endereço antigo); na mesma rua eles ficam.
 */
export function preencherCEP(atual: Campos, achado: EnderecoDoCEP, anterior: Campos = {}) {
  const mesmaRua = !vazio(atual.logradouro) && !vazio(achado.logradouro) && igual(atual.logradouro, achado.logradouro, "logradouro");
  const campos = ["logradouro", "bairro", "cidade", "uf", "codigo_ibge", ...(mesmaRua ? [] : ["numero", "complemento"])].filter((k) => k in atual);
  const so = (o: Campos) => Object.fromEntries(campos.map((k) => [k, o[k]]));
  return preencher(so(atual), so(achado as Campos), anterior, [{ campos, ancoras: ["logradouro"] }]);
}

/* ---------- Desfazer exatamente o que foi preenchido ---------- */

/** De onde veio o que está nos campos: do documento (consulta do CNPJ, cadastro escolhido ou gravado) ou da consulta do CEP. */
export type Origem = "documento" | "cep";

/**
 * O que escreve nos campos de um formulário e lembra o que escreveu, para trocar ou desfazer só isso: o que a pessoa digitou fica. `ler` devolve
 * os campos como estão agora e `gravar` aplica as mudanças (atualize na hora o que `ler` devolve: desfazer e preencher vêm um atrás do outro).
 */
export function criarEscritor(ler: () => Campos, gravar: (mudancas: Campos) => void) {
  let escrito: Record<Origem, Campos> = { documento: {}, cep: {} };
  const tudo = () => ({ ...escrito.cep, ...escrito.documento });
  /** O que o cadastro escolhido ou gravado tinha: para onde o endereço volta quando o CEP novo não é achado. */
  let registro: Campos = {};
  /** Os campos que o escritor (não a pessoa) deixou vazios: só neles o gravado volta. */
  const apagados = new Set<string>();
  const anotar = (mudancas: Campos) => {
    for (const [k, v] of Object.entries(mudancas)) {
      if (vazio(v)) apagados.add(k);
      else apagados.delete(k);
    }
  };
  const cheios = (valores: Campos) => Object.fromEntries(Object.entries(valores).filter(([, v]) => !vazio(v)));
  const aplicar = (origem: Origem, mudancas: Campos) => {
    if (!Object.keys(mudancas).length) return mudancas;
    const outra: Origem = origem === "cep" ? "documento" : "cep";
    const resto = { ...escrito[outra] };
    for (const k of Object.keys(mudancas)) delete resto[k];
    escrito = { ...escrito, [outra]: resto, [origem]: { ...escrito[origem], ...mudancas } };
    anotar(mudancas);
    gravar(mudancas);
    return mudancas;
  };
  /** Tira o que a `origem` escreveu e ninguém mexeu; `padroes` diz o valor de volta quando não é o vazio. */
  const desfazer = (origem: Origem, padroes: Campos = {}, campos?: string[]) => {
    const atual = ler();
    const mudancas: Campos = {};
    const fica: Campos = {};
    for (const [k, v] of Object.entries(escrito[origem])) {
      if (campos && !campos.includes(k)) fica[k] = v;
      // o que a consulta apagou (vazio escrito) também volta ao valor gravado
      else if (atual[k] === v && (!vazio(v) || !vazio(padroes[k]))) mudancas[k] = k in padroes ? padroes[k] : "";
    }
    escrito = { ...escrito, [origem]: fica };
    if (origem === "documento" && !campos) registro = {}; // o documento saiu: o cadastro dele não volta sob outro
    if (!Object.keys(mudancas).length) return;
    anotar(mudancas);
    gravar(mudancas);
  };
  const preencherDoDocumento = (novo: Campos, grupos: GrupoCampos[] = [], completar: (m: Campos) => Campos = (m) => m, substituiveis: Campos = {}) =>
    aplicar("documento", completar(preencher(ler(), novo, { ...substituiveis, ...tudo() }, grupos).mudancas));
  return {
    /** Devolve o que mudou. `substituiveis`: só nesta vez, o que está como estes valores também pode ser trocado («Buscar dados» no gravado). */
    preencher: preencherDoDocumento,
    preencherCEP(achado: EnderecoDoCEP, completar: (m: Campos) => Campos = (m) => m) {
      return aplicar("cep", completar(preencherCEP(ler(), achado, tudo()).mudancas));
    },
    desfazer,
    /**
     * O CEP novo não foi achado: o endereço que o documento tinha posto para outro CEP não vale para este. O que o cadastro tinha (`salvo`, ou o
     * que foi assumido) volta, e continua trocável por um CEP que se ache; o que a pessoa digitou não muda.
     */
    cepFalhou(cep: string, salvo: Campos = {}) {
      const antes = escrito.documento.cep;
      if (vazio(antes) || digits(String(antes)) === digits(cep)) return;
      desfazer("documento", {}, DO_ENDERECO);
      const volta = { ...registro, ...salvo };
      const atual = ler();
      aplicar("documento", Object.fromEntries(DO_ENDERECO.filter((k) => apagados.has(k) && vazio(atual[k]) && !vazio(volta[k])).map((k) => [k, volta[k]])));
    },
    /** Estes valores que já estão nos campos vieram do documento (cadastro escolhido ou gravado, «Buscar dados»): podem ser trocados e desfeitos. */
    assumir(valores: Campos) {
      registro = cheios(valores);
      const cep = Object.fromEntries(Object.entries(escrito.cep).filter(([k]) => !(k in registro)));
      escrito = { cep, documento: { ...escrito.documento, ...registro } };
    },
    /** O cadastro que tinha saído voltou (o mesmo número redigitado): enche o que está vazio, sem escrever por cima de nada. */
    retomar(valores: Campos, grupos: GrupoCampos[] = []) {
      preencherDoDocumento(valores, grupos);
      registro = cheios(valores);
    },
    /** Estes campos passaram a mostrar outra linha (um endereço removido): o que foi escrito neles não se troca nem se desfaz. */
    soltar(campos: string[]) {
      for (const valores of [escrito.documento, escrito.cep, registro]) for (const k of campos) delete valores[k];
      for (const k of campos) apagados.delete(k);
    },
    esquecer() {
      escrito = { documento: {}, cep: {} };
      registro = {};
      apagados.clear();
    },
  };
}
export type Escritor = ReturnType<typeof criarEscritor>;

/* ---------- Vários CNPJs colados de uma vez ---------- */

/**
 * CNPJs de um texto colado (um por linha, ou separados por vírgula, ponto e vírgula ou espaço). Devolve lista só quando há pelo menos dois
 * candidatos e um deles é válido; senão `[]` (a colagem segue como texto normal). O candidato com dígito errado vem como foi escrito, para a
 * tela mostrar o que não passou.
 */
export function separarCNPJs(texto: string): string[] {
  const partes = texto
    .split(/[\s,;|]+/)
    .map((p) => p.replace(/^[^0-9a-z]+|[^0-9a-z]+$/gi, ""))
    .filter((p) => {
      const limpo = p.replace(/[^0-9a-z]/gi, "");
      return limpo.length >= 12 && limpo.length <= 14 && digits(limpo).length >= 6;
    });
  if (partes.length < 2 || !partes.some(validarCNPJ)) return [];
  return [...new Set(partes.map((p) => (validarCNPJ(p) ? limparCNPJ(p) : p)))];
}
