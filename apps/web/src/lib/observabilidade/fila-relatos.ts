import { abaDeSuporte, gravarJson, lerJson } from "../armazenamento.ts";
import { comTrava } from "../trava.ts";

export type Relato = {
  id: string;
  mensagem: string;
  erroId?: string;
  captura?: string;
  tags: Record<string, string>;
};

type RelatoPendente = Relato & { guardadoEm: number; tentativas: number };

const chave = "nitrous:relatos-pendentes";
const limite = 5;
const maxTentativas = 5;
const validade = 7 * 24 * 60 * 60 * 1000;
let reenviar: (() => Promise<void>) | undefined;

function ler(): RelatoPendente[] {
  return lerJson<Partial<RelatoPendente>[]>("local", chave, [], Array.isArray).map((relato) => ({
    ...relato,
    guardadoEm: relato.guardadoEm ?? Date.now(),
    tentativas: relato.tentativas ?? 0,
  }) as RelatoPendente);
}

function guardarFila(fila: RelatoPendente[]) {
  // Sem gravar, o relato não entra na fila (guardarRelato devolve false) e o envio para, em vez de reenviar em laço.
  if (!gravarJson("local", chave, fila)) throw new Error("Sem armazenamento");
}

function vigente(relato: RelatoPendente) {
  return relato.tentativas < maxTentativas && Date.now() - relato.guardadoEm < validade;
}

function rejeicaoPermanente(erro: unknown) {
  const status = erro instanceof Error && "status" in erro ? erro.status : undefined;
  return typeof status === "number" && status >= 400 && status < 500 && status !== 408 && status !== 429;
}

// CD-17 (SUP-01): a fila é do aparelho de quem atende. A aba de suporte não grava nela (o relato sumiria com a aba) nem a envia
// (a retirada ficaria só na memória e a aba normal mandaria tudo de novo).
export async function guardarRelato(relato: Relato) {
  if (abaDeSuporte()) return false;
  try {
    await comTrava(chave, async () => {
      const fila = ler().filter(vigente);
      if (fila.some(({ id }) => id === relato.id)) return;
      if (fila.length >= limite) throw new Error("Fila cheia");
      guardarFila([...fila, { ...relato, guardadoEm: Date.now(), tentativas: 0 }]);
    });
    if (navigator.onLine) void reenviar?.();
    return true;
  } catch {
    // melhor-esforço: fila cheia ou sem armazenamento: quem chama recebe false e avisa a pessoa
    return false;
  }
}

export function iniciarFila(enviar: (relato: Relato) => Promise<void>) {
  const esvaziar = async () => {
    try {
      await comTrava(chave, async () => {
        while (navigator.onLine && !abaDeSuporte()) {
          const fila = ler();
          const [relato, ...resto] = fila.filter(vigente);
          if (!relato) {
            if (fila.length) guardarFila([]);
            return;
          }
          try {
            await enviar(relato);
          } catch (erro) {
            relato.tentativas++;
            if (!rejeicaoPermanente(erro) && vigente(relato)) {
              guardarFila([relato, ...resto]);
              return;
            }
          }
          guardarFila(resto);
        }
      });
    } catch {
      // melhor-esforço: O armazenamento pode estar indisponível ou inacessível neste aparelho.
    }
  };
  reenviar = esvaziar;
  window.addEventListener("online", esvaziar);
  void esvaziar();
}
