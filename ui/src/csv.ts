import Papa from "papaparse";

// What a spreadsheet would run as a formula. Phone numbers such as
// +48 500-100-200 are left alone, or they would be exported with an apostrophe.
const FORMULA = /^(?!\+\d[\d\s()-]*$)[=+\-@\t\r]/;

export const toCsv = (rows: object[]): string => Papa.unparse(rows, { escapeFormulae: FORMULA });

/** Takes away the apostrophe that toCsv, or a spreadsheet, put before a value. */
export const unescapeFormula = (s: string): string => (s.startsWith("'") && /^[=+\-@]/.test(s.slice(1)) ? s.slice(1) : s);
