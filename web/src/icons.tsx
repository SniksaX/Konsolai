import * as React from "react";

export interface IconProps {
  readonly size?: number;
  readonly className?: string;
}

function svgProps(size: number, className?: string): Record<string, unknown> {
  return {
    width: size,
    height: size,
    viewBox: "0 0 24 24",
    fill: "none",
    stroke: "currentColor",
    strokeWidth: 1.7,
    strokeLinecap: "round",
    strokeLinejoin: "round",
    className,
    "aria-hidden": "true",
    focusable: "false",
  };
}

export function IconLogo({ size = 22, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M4 7.5 12 3l8 4.5v9L12 21l-8-4.5z" />
      <path d="M8 12h8M12 8v8" />
    </svg>
  );
}

export function IconPlus({ size = 16, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M12 5v14M5 12h14" />
    </svg>
  );
}

export function IconSearch({ size = 16, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <circle cx="11" cy="11" r="6" />
      <path d="m16 16 4 4" />
    </svg>
  );
}

export function IconChat({ size = 16, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M4 5h16v11H9l-5 4z" />
      <path d="M8 9h8M8 12h5" />
    </svg>
  );
}

export function IconRoute({ size = 16, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <circle cx="6" cy="18" r="2" />
      <circle cx="18" cy="6" r="2" />
      <path d="M8 18h6a4 4 0 0 0 0-8H9a4 4 0 0 1 0-4h7" />
    </svg>
  );
}

export function IconSend({ size = 16, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M4 12 20 4l-5 16-3.5-7z" />
      <path d="m11.5 13 3-3" />
    </svg>
  );
}

export function IconStop({ size = 16, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <rect x="6" y="6" width="12" height="12" rx="2" />
    </svg>
  );
}

export function IconChevron({ size = 14, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="m8 5 7 7-7 7" />
    </svg>
  );
}

export function IconCopy({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <rect x="9" y="9" width="11" height="11" rx="2" />
      <path d="M15 5H6a2 2 0 0 0-2 2v9" />
    </svg>
  );
}

export function IconCheck({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="m5 12 5 5L20 7" />
    </svg>
  );
}

export function IconFile({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M7 3h7l4 4v14H7z" />
      <path d="M14 3v5h5M10 13h5M10 17h5" />
    </svg>
  );
}

export function IconFolder({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M3 6h7l2 2h9v11H3z" />
    </svg>
  );
}

/** IconFolderOpen marks an expanded project in the sidebar. */
export function IconFolderOpen({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M3 19V6h7l2 2h7v3" />
      <path d="M3 19l3-8h16l-3 8z" />
    </svg>
  );
}

/** IconFolderPlus opens another folder as a workspace. */
export function IconFolderPlus({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M3 6h7l2 2h9v11H3z" />
      <path d="M12 11v5M9.5 13.5h5" />
    </svg>
  );
}

/** IconSidebar shows or hides the sessions sidebar. */
export function IconSidebar({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <rect x="3" y="4" width="18" height="16" rx="2.5" />
      <path d="M9 4v16" />
    </svg>
  );
}

export function IconTerminal({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <rect x="3" y="4" width="18" height="16" rx="2" />
      <path d="m7 9 3 3-3 3M13 15h4" />
    </svg>
  );
}

export function IconWarning({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M12 3 2 21h20z" />
      <path d="M12 9v5M12 17h.01" />
    </svg>
  );
}

export function IconInfo({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <circle cx="12" cy="12" r="9" />
      <path d="M12 11v5M12 8h.01" />
    </svg>
  );
}

export function IconCloud({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M6 18a4 4 0 0 1 0-8 6 6 0 0 1 11.5-1.5A4.5 4.5 0 0 1 17.5 18z" />
    </svg>
  );
}

export function IconClose({ size = 16, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="m6 6 12 12M18 6 6 18" />
    </svg>
  );
}

export function IconMenu({ size = 16, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M4 7h16M4 12h16M4 17h16" />
    </svg>
  );
}

export function IconUser({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <circle cx="12" cy="8" r="4" />
      <path d="M4 21a8 8 0 0 1 16 0" />
    </svg>
  );
}

export function IconAssistant({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <rect x="4" y="7" width="16" height="11" rx="3" />
      <path d="M12 3v4M9 21v-3M15 21v-3M9 12h.01M15 12h.01" />
    </svg>
  );
}

export function IconTool({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M14.5 4.5a4.5 4.5 0 0 0-5.9 5.9L4 15v5h5l4.6-4.6a4.5 4.5 0 0 0 5.9-5.9l-2.8 2.8-2.1-2.1z" />
    </svg>
  );
}

export function IconContext({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M4 6h16M4 12h10M4 18h13" />
      <circle cx="18" cy="12" r="2" />
    </svg>
  );
}

export function IconClock({ size = 14, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <circle cx="12" cy="12" r="9" />
      <path d="M12 7v5l3 2" />
    </svg>
  );
}

export function IconRefresh({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M20 11a8 8 0 1 0-2.3 6.7" />
      <path d="M20 5v6h-6" />
    </svg>
  );
}

export function IconTrash({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M5 7h14M9 7V5h6v2M7 7l1 13h8l1-13" />
      <path d="M10 11v5M14 11v5" />
    </svg>
  );
}

export function IconEdit({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M4 20h4l11-11-4-4L4 16z" />
      <path d="m13 6 4 4" />
    </svg>
  );
}

export function IconMore({ size = 16, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <circle cx="12" cy="5" r="1.2" fill="currentColor" />
      <circle cx="12" cy="12" r="1.2" fill="currentColor" />
      <circle cx="12" cy="19" r="1.2" fill="currentColor" />
    </svg>
  );
}

export function IconCommand({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M8 4a3 3 0 1 0 3 3v10a3 3 0 1 0 3-3H6a3 3 0 1 0 3 3z" />
    </svg>
  );
}

export function IconDiff({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M7 4v10M4 8h6" />
      <path d="M17 20V10M14 17h6" />
      <path d="M4 20h16" />
    </svg>
  );
}

/** Two circular arrows: the regenerate action (never a check mark). */
export function IconRegenerate({ size = 15, className }: IconProps): React.ReactElement {
  return (
    <svg {...svgProps(size, className)}>
      <path d="M20 11a8 8 0 0 0-13.7-5.6L4 8" />
      <path d="M4 4v4h4" />
      <path d="M4 13a8 8 0 0 0 13.7 5.6L20 16" />
      <path d="M20 20v-4h-4" />
    </svg>
  );
}

export function IconGear({ size = 16, className }: { readonly size?: number; readonly className?: string }): React.ReactElement {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
      aria-hidden="true"
      focusable="false"
    >
      <circle cx="12" cy="12" r="3.2" />
      <path d="M19 12a7 7 0 0 0-.1-1.2l2-1.5-2-3.4-2.3 1a7 7 0 0 0-2-1.2L14.2 3h-4.4l-.4 2.7a7 7 0 0 0-2 1.2l-2.3-1-2 3.4 2 1.5A7 7 0 0 0 5 12c0 .4 0 .8.1 1.2l-2 1.5 2 3.4 2.3-1a7 7 0 0 0 2 1.2l.4 2.7h4.4l.4-2.7a7 7 0 0 0 2-1.2l2.3 1 2-3.4-2-1.5c.1-.4.1-.8.1-1.2Z" />
    </svg>
  );
}
