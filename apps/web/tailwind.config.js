/** @type {import('tailwindcss').Config} */
export default {
  content: ["./index.html", "./src/**/*.{ts,tsx}"],
  theme: {
    extend: {
      colors: {
        brand: {
          50: "#F1FAF4",
          100: "#DDF5E6",
          700: "#078443",
          800: "#056B36",
          900: "#04522A",
        },
        mint: "#B9EBCB",
        surface: "#FFFFFF",
        "surface-muted": "#F4F6F3",
        bg: "#F5F8F4",
        border: "#E2E9E3",
        text: "#17251D",
        "text-muted": "#68736D",
        success: "#159451",
        warning: "#B7791F",
        danger: "#DC4545",
        info: "#3976C6",
      },
      borderRadius: {
        sm: "8px",
        md: "12px",
        lg: "18px",
        card: "40px",
      },
      boxShadow: {
        card: "0 2px 8px rgba(23, 37, 29, .06)",
        popover: "0 12px 32px rgba(23, 37, 29, .14)",
        auth: "0 24px 60px -24px rgba(23, 37, 29, .18)",
      },
    },
  },
  plugins: [],
};