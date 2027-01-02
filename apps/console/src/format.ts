const nf = new Intl.NumberFormat("pt-BR");
const nf2 = new Intl.NumberFormat("pt-BR", { maximumFractionDigits: 2 });
const nf1 = new Intl.NumberFormat("pt-BR", { maximumFractionDigits: 1, minimumFractionDigits: 1 });
const nfMoeda = new Intl.NumberFormat("pt-BR", { minimumFractionDigits: 2, maximumFractionDigits: 2 });

export const num = (n: number) => nf.format(Math.round(n));
export const dec = (n: number) => nf2.format(n);
export const pct = (n: number, casas = 0) => (casas ? nf1.format(n) : nf.format(Math.round(n))) + "%";
export const brl = (n: number) => "R$ " + nfMoeda.format(n);
export const usd = (n: number) => "US$ " + nfMoeda.format(n);
const nfFina = new Intl.NumberFormat("pt-BR", { minimumFractionDigits: 2, maximumFractionDigits: 4 });
/** US$ com até 4 casas: frações de centavo (custo de IA) não viram «US$ 0,00». */
export const usdFino = (n: number) => "US$ " + nfFina.format(n);
/** «2026-12» → «dezembro de 2026». */
export const mesAno = (mes: string) => new Date(mes + "-15T12:00:00Z").toLocaleDateString("pt-BR", { month: "long", year: "numeric", timeZone: "UTC" });

export function bytes(n: number | undefined | null): string {
  if (!n || n < 0) return "0 B";
  const u = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < u.length - 1) {
    v /= 1024;
    i++;
  }
  return (i === 0 ? nf.format(v) : nf1.format(v)) + " " + u[i];
}

export function bps(n: number): string {
  if (n >= 1e6) return nf1.format(n / 1e6) + " Mb/s";
  if (n >= 1e3) return nf1.format(n / 1e3) + " kb/s";
  return nf.format(n) + " b/s";
}

const fusoSP = { timeZone: "America/Sao_Paulo" } as const;
export const data = (iso?: string | null) => (iso ? new Date(iso).toLocaleDateString("pt-BR", fusoSP) : "—");
export const dataHora = (iso?: string | null) =>
  iso ? new Date(iso).toLocaleString("pt-BR", { ...fusoSP, day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit" }) : "—";
export const diaMes = (iso: string) => new Date(iso).toLocaleDateString("pt-BR", { ...fusoSP, day: "2-digit", month: "2-digit" });
export const hora = (iso: string) => new Date(iso).toLocaleTimeString("pt-BR", { ...fusoSP, hour: "2-digit", minute: "2-digit" });

/** «há 12 min», «há 3 h», «ontem», ou a data. */
export function relativo(iso?: string | null): string {
  if (!iso) return "nunca";
  const s = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
  if (s < 60) return "agora";
  if (s < 3600) return `há ${Math.floor(s / 60)} min`;
  if (s < 86400) return `há ${Math.floor(s / 3600)} h`;
  if (s < 2 * 86400) return "ontem";
  if (s < 30 * 86400) return `há ${Math.floor(s / 86400)} dias`;
  return data(iso);
}

export function cnpj(v: string): string {
  const d = v.replace(/\D/g, "");
  if (d.length !== 14) return v || "—";
  return `${d.slice(0, 2)}.${d.slice(2, 5)}.${d.slice(5, 8)}/${d.slice(8, 12)}-${d.slice(12)}`;
}

export const diaCurto = (ymd: string) => ymd.slice(8, 10) + "/" + ymd.slice(5, 7);

/** Número do servidor (ou conta) como se digita num campo: vírgula decimal e sem separador de milhar, que o `parseNum` leria como decimal. */
export const paraCampo = (v: number | string) => String(v).replace(".", ",");
