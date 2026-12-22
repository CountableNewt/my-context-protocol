import { ImageResponse } from "next/og";

export const alt =
  "MyContextProtocol — hosted MCP endpoint for SKILL.md repos";

export const size = { width: 1200, height: 630 };

export const contentType = "image/png";

/** 1200×630 Open Graph / Twitter large-card image (recommended aspect ~1.91:1). */
export default function OpenGraphImage() {
  return new ImageResponse(
    (
      <div
        style={{
          width: "100%",
          height: "100%",
          display: "flex",
          flexDirection: "column",
          justifyContent: "space-between",
          padding: "46px 64px 40px",
          backgroundColor: "#0d0d0d",
          color: "#fafafa",
          position: "relative",
          fontFamily: "sans-serif",
        }}
      >
        {/* Subtle emerald & neutral ambient glow behind the SKILL.md card */}
        <div
          style={{
            position: "absolute",
            right: 40,
            top: 64,
            width: 560,
            height: 490,
            borderRadius: 9999,
            backgroundImage:
              "radial-gradient(circle, rgba(110,231,183,0.14) 0%, rgba(52,168,107,0.06) 44%, rgba(13,13,13,0) 74%)",
            display: "flex",
          }}
        />

        {/* Subtle dot grid texture */}
        <div
          style={{
            position: "absolute",
            top: 0,
            left: 0,
            right: 0,
            bottom: 0,
            backgroundImage:
              "radial-gradient(circle at 1px 1px, rgba(255,255,255,0.045) 1px, transparent 0)",
            backgroundSize: "32px 32px",
            display: "flex",
          }}
        />

        {/* Top header bar */}
        <div
          style={{
            display: "flex",
            alignItems: "center",
            justifyContent: "space-between",
            position: "relative",
            width: "100%",
          }}
        >
          <div
            style={{
              display: "flex",
              alignItems: "center",
              gap: 16,
            }}
          >
            <svg width="42" height="42" viewBox="0 0 32 32">
              <defs>
                <linearGradient id="og-hex-grad" x1="0" y1="0" x2="1" y2="1">
                  <stop offset="0%" stopColor="#6EE7B7" />
                  <stop offset="100%" stopColor="#34A86B" />
                </linearGradient>
              </defs>
              <rect
                x="1"
                y="1"
                width="30"
                height="30"
                rx="7"
                fill="#131614"
                stroke="#2D3D33"
                strokeWidth="1.5"
              />
              <polygon
                points="16,5.5 25.1,10.75 25.1,21.25 16,26.5 6.9,21.25 6.9,10.75"
                fill="none"
                stroke="#86C59E"
                strokeWidth="2"
                strokeLinejoin="round"
              />
              <polygon
                points="16,10.5 20.8,13.25 20.8,18.75 16,21.5 11.2,18.75 11.2,13.25"
                fill="url(#og-hex-grad)"
              />
            </svg>
            <span
              style={{
                fontSize: 26,
                fontWeight: 600,
                letterSpacing: -0.7,
                color: "#fafafa",
              }}
            >
              MyContextProtocol
            </span>
          </div>

          <div
            style={{
              display: "flex",
              alignItems: "center",
              gap: 10,
              padding: "9px 18px",
              borderRadius: 9999,
              border: "1px solid rgba(255,255,255,0.14)",
              backgroundColor: "rgba(24,24,27,0.7)",
              fontSize: 18,
              color: "#a1a1aa",
            }}
          >
            <div
              style={{
                width: 10,
                height: 10,
                borderRadius: 9999,
                backgroundColor: "#4ade80",
                display: "flex",
              }}
            />
            <span>hosted /mcp</span>
          </div>
        </div>

        {/* Main split hero */}
        <div
          style={{
            display: "flex",
            alignItems: "center",
            justifyContent: "space-between",
            gap: 48,
            position: "relative",
            width: "100%",
          }}
        >
          {/* Left headline + description */}
          <div
            style={{
              display: "flex",
              flexDirection: "column",
              width: "49%",
            }}
          >
            <div
              style={{
                display: "flex",
                flexDirection: "column",
                fontSize: 56,
                fontWeight: 500,
                lineHeight: 1.12,
                letterSpacing: -2.2,
              }}
            >
              <span style={{ color: "#fafafa" }}>You’ve explained</span>
              <span style={{ color: "#8a8a93" }}>this before.</span>
            </div>
            <div
              style={{
                marginTop: 24,
                fontSize: 23,
                lineHeight: 1.55,
                color: "#a1a1aa",
                display: "flex",
                flexWrap: "wrap",
              }}
            >
              Keep conventions in Git as SKILL.md files and serve them to your
              AI tools over MCP.
            </div>
          </div>

          {/* Right SKILL.md card */}
          <div
            style={{
              display: "flex",
              flexDirection: "column",
              width: "47%",
              backgroundColor: "rgba(22, 23, 25, 0.92)",
              border: "1px solid rgba(255, 255, 255, 0.16)",
              borderRadius: 18,
              overflow: "hidden",
              boxShadow: "0 20px 48px rgba(0, 0, 0, 0.5)",
            }}
          >
            <div
              style={{
                display: "flex",
                alignItems: "center",
                justifyContent: "space-between",
                padding: "18px 24px",
                borderBottom: "1px solid rgba(255, 255, 255, 0.1)",
                fontSize: 19,
                color: "#e4e4e7",
              }}
            >
              <span>code-review / SKILL.md</span>
              <div
                style={{
                  display: "flex",
                  alignItems: "center",
                  gap: 7,
                  fontSize: 16,
                  color: "#4ade80",
                }}
              >
                <div
                  style={{
                    width: 8,
                    height: 8,
                    borderRadius: 9999,
                    backgroundColor: "#4ade80",
                    display: "flex",
                  }}
                />
                <span>live</span>
              </div>
            </div>

            <div
              style={{
                display: "flex",
                flexDirection: "column",
                gap: 10,
                padding: "24px 24px 26px",
                fontSize: 20,
                lineHeight: 1.45,
                color: "#f4f4f5",
              }}
            >
              <span style={{ color: "#6ee7b7", fontWeight: 600 }}>
                # Before you ship
              </span>
              <span>- Question the assumptions.</span>
              <span>- Look for the edge cases.</span>
              <span>- Leave it better than you found it.</span>
            </div>

            <div
              style={{
                display: "flex",
                padding: "15px 24px",
                borderTop: "1px solid rgba(255, 255, 255, 0.09)",
                fontSize: 16,
                color: "#71717a",
              }}
            >
              Your instructions. Ready for your agent.
            </div>
          </div>
        </div>

        {/* Footer bar */}
        <div
          style={{
            display: "flex",
            alignItems: "center",
            justifyContent: "space-between",
            borderTop: "1px solid rgba(255, 255, 255, 0.1)",
            paddingTop: 20,
            fontSize: 18,
            color: "#71717a",
            position: "relative",
            width: "100%",
          }}
        >
          <span>Open source · Git-backed skills</span>
          <span>mycontextprotocol.dev</span>
        </div>
      </div>
    ),
    { ...size },
  );
}
