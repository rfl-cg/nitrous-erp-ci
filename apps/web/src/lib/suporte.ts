// CD-17: acesso de suporte (só leitura) nesta aba. O token vive no sessionStorage, sem renovação; acabou, a aba volta ao normal.
import { apagar, gravarJson, lerJson } from "./armazenamento";

export type Suporte = { token: string; ate: string };
const CHAVE = "nitrous.suporte";
const ehSuporte = (v: unknown): v is Suporte => typeof v === "object" && v !== null && typeof (v as Suporte).token === "string" && typeof (v as Suporte).ate === "string";

/** O acesso guardado nesta aba, se ainda está no prazo. */
export function lerSuporte(): Suporte | null {
  const s = lerJson("sessao", CHAVE, null as Suporte | null, ehSuporte);
  if (s && Date.parse(s.ate) > Date.now()) return s;
  if (s) apagar("sessao", CHAVE);
  return null;
}
export const guardarSuporte = (s: Suporte) => gravarJson("sessao", CHAVE, s);
export const esquecerSuporte = () => apagar("sessao", CHAVE);
/** Para onde a aba vai quando o acesso acaba. */
export const TELA_SUPORTE = "/suporte-entrar";
