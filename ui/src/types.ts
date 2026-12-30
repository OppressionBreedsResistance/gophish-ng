export interface Person {
  first_name: string;
  last_name: string;
  email: string;
  position: string;
  phone: string;
}

export interface Attachment {
  name: string;
  type: string;
  content: string;
  password: string;
}

export interface Template {
  id: number;
  name: string;
  envelope_sender: string;
  subject: string;
  text: string;
  html: string;
  modified_date: string;
  attachments: Attachment[] | null;
}

export interface Page {
  id: number;
  name: string;
  html: string;
  capture_credentials: boolean;
  capture_passwords: boolean;
  redirect_url: string;
  modified_date: string;
}

export interface Header {
  key: string;
  value: string;
}

/** How gophish signs in to a mail server. */
export interface Login {
  username?: string;
  password?: string;
  /** Empty for a username and password. */
  auth_type: "" | "google" | "microsoft";
  oauth_client_id?: string;
  oauth_client_secret?: string;
  oauth_tenant?: string;
  /** Set by the server once the owner of the account allowed it. */
  oauth_connected?: boolean;
  oauth_account?: string;
  ignore_cert_errors: boolean;
}

export interface Profile extends Login {
  id: number;
  name: string;
  interface_type: string;
  host: string;
  from_address: string;
  headers: Header[] | null;
  modified_date: string;
}

export interface GroupSummary {
  id: number;
  name: string;
  num_targets: number;
  modified_date: string;
}

export interface Group {
  id: number;
  name: string;
  modified_date: string;
  targets: Person[] | null;
}

export interface Stats {
  total: number;
  sent: number;
  opened: number;
  clicked: number;
  submitted_data: number;
  email_reported: number;
  attachment_opened: number;
  error: number;
}

export interface CampaignSummary {
  id: number;
  name: string;
  status: string;
  created_date: string;
  launch_date: string;
  send_by_date: string;
  completed_date: string;
  campaign_type: string;
  stats: Stats;
}

/** A campaign that is not completed, with the objects it uses. */
export interface ActiveCampaign {
  id: number;
  name: string;
  status: string;
  campaign_type: string;
  launch_date: string;
  template_id: number;
  page_id: number;
  smtp_id: number;
  waiting: number;
  unsent: number;
  failed: number;
  missing: ("template" | "page" | "smtp")[];
}

export interface Result extends Person {
  id: string;
  status: string;
  ip: string;
  latitude: number;
  longitude: number;
  send_date: string;
  reported: boolean;
  attachment_opened: boolean;
}

export interface Event {
  email: string;
  time: string;
  message: string;
  details: string;
}

export interface CampaignResults {
  id: number;
  name: string;
  status: string;
  results: Result[] | null;
  timeline: Event[] | null;
  /** When the recipients were made anonymous. */
  personal_data_removed?: string;
}

/** A group that has people of a campaign. */
export interface CampaignGroup {
  id: number;
  name: string;
  num_targets: number;
  in_campaign: number;
}

export interface ConfigTemplate {
  name: string;
  envelope_sender: string;
  subject: string;
  text: string;
  html: string;
  modified_date?: string;
  attachments: { name: string; type: string; size: number; sha256?: string; password_protected: boolean }[];
}

export interface CampaignConfig {
  name: string;
  campaign_type: string;
  url: string;
  host_attachment: boolean;
  launch_date: string;
  send_by_date: string;
  groups: { name: string; num_targets: number }[];
  recipients: number;
  template?: ConfigTemplate;
  page?: Omit<Page, "id" | "modified_date"> & { modified_date?: string };
  smtp?: Pick<Profile, "name" | "host" | "username" | "from_address" | "ignore_cert_errors" | "headers"> & {
    modified_date?: string;
    /** Only known for a profile that is being chosen, not in the history. */
    auth_type?: Profile["auth_type"];
    not_connected?: boolean;
  };
}

export interface Revision {
  id: number;
  created_date: string;
  action: "launched" | "edited" | "resumed";
  config: CampaignConfig;
}

export interface ConfigHistory {
  status: string;
  current: CampaignConfig;
  revisions: Revision[];
  queue: { waiting: number; in_flight: number; unsent: number; not_queued: string[]; failed: number; reached: number };
}

export interface User {
  id: number;
  username: string;
  role: { slug: string; name: string };
  password_change_required: boolean;
  account_locked: boolean;
  last_login: string;
  two_factor_enabled: boolean;
}

export interface Webhook {
  id: number;
  name: string;
  url: string;
  secret: string;
  is_active: boolean;
}

export interface Imap extends Login {
  enabled: boolean;
  host: string;
  port: number | string;
  tls: boolean;
  folder: string;
  restrict_domain: string;
  delete_reported_campaign_email: boolean;
  imap_freq: number | string;
  last_login?: string;
}
