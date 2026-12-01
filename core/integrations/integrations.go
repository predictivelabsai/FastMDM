// Package integrations describes the warehouse and lakehouse connectors FastMDM is
// designed to read sources from and publish golden records to. In 0.2.0 they are
// stubs: the pages show realistic setup steps and config, and "Test connection"
// explains that the connector is not enabled yet. No credentials are stored.
package integrations

// Field is one connection setting.
type Field struct {
	Key, Label, Example, Help string
	Secret                    bool
}

// Snippet is a code or config block shown on the integration page.
type Snippet struct {
	Title, Lang, Code string
}

// Integration is one connector.
type Integration struct {
	Key         string
	Name        string
	Vendor      string
	Status      string // stub
	Summary     string
	Auth        string
	Reads       string
	Writes      string
	Capability  map[string]string // metadata, lineage, read, write_back, cdc
	Fields      []Field
	Steps       []string
	Snippets    []Snippet
	DocsURL     string
	DriverNotes string
}

var all = []Integration{
	{
		Key: "databricks", Name: "Databricks", Vendor: "Databricks Unity Catalog", Status: "stub",
		Summary:    "Read counterparty tables from Unity Catalog with a SQL warehouse, and write golden records and crosswalks back as Delta tables.",
		Auth:       "OAuth machine-to-machine (service principal) or a personal access token for a pilot.",
		Reads:      "main.core_banking.counterparties, any UC table or view you map",
		Writes:     "main.mdm.golden_counterparty, main.mdm.crosswalk (source id to golden id)",
		Capability: map[string]string{"read": "planned", "write_back": "planned", "metadata": "planned (UC information_schema)", "lineage": "planned (system.access.table_lineage)", "cdc": "planned (Delta change data feed)"},
		Fields: []Field{
			{"host", "Workspace host", "adb-1234567890123456.7.azuredatabricks.net", "Without https://", false},
			{"http_path", "SQL warehouse HTTP path", "/sql/1.0/warehouses/abc123def456", "Compute > SQL warehouses > Connection details", false},
			{"catalog", "Catalog", "main", "", false},
			{"schema", "Schema", "core_banking", "", false},
			{"client_id", "Service principal client id", "00000000-0000-0000-0000-000000000000", "", false},
			{"client_secret", "Service principal secret", "", "Stored in the secret manager, never in FastMDM's database", true},
		},
		Steps: []string{
			"Create a service principal and grant it USE CATALOG, USE SCHEMA and SELECT on the source schema.",
			"Grant CREATE TABLE and MODIFY on main.mdm if you want golden records written back.",
			"Copy the SQL warehouse HTTP path; a serverless warehouse is fine for this volume.",
			"Add the settings below as environment variables on the FastMDM app and restart.",
			"Map columns once (legal_name, lei, bic, ...). The mapping is saved with each load for lineage.",
		},
		Snippets: []Snippet{
			{"Environment", "bash", "FASTMDM_DATABRICKS_HOST=adb-1234567890123456.7.azuredatabricks.net\nFASTMDM_DATABRICKS_HTTP_PATH=/sql/1.0/warehouses/abc123def456\nFASTMDM_DATABRICKS_CATALOG=main\nFASTMDM_DATABRICKS_SCHEMA=core_banking\nFASTMDM_DATABRICKS_CLIENT_ID=...\nFASTMDM_DATABRICKS_CLIENT_SECRET=...   # from your secret manager"},
			{"Grants", "sql", "GRANT USE CATALOG ON CATALOG main TO `fastmdm-sp`;\nGRANT USE SCHEMA, SELECT ON SCHEMA main.core_banking TO `fastmdm-sp`;\nGRANT CREATE TABLE, MODIFY ON SCHEMA main.mdm TO `fastmdm-sp`;"},
			{"Source query", "sql", "SELECT cpty_id AS source_id, cpty_name AS legal_name, bic, addr_line1 AS address_line,\n       country_cd AS country\nFROM main.core_banking.counterparties\nWHERE _change_type IS NULL OR _change_type <> 'delete';"},
		},
		DocsURL:     "https://docs.databricks.com/en/dev-tools/go-sql-driver.html",
		DriverNotes: "Go driver: github.com/databricks/databricks-sql-go",
	},
	{
		Key: "snowflake", Name: "Snowflake", Vendor: "Snowflake", Status: "stub",
		Summary:    "Pull KYC and client tables with key-pair auth, and publish golden counterparties and parent links for risk views.",
		Auth:       "Key-pair authentication for a service user (recommended), or OAuth.",
		Reads:      "PROD.KYC.CLIENT_ENTITY",
		Writes:     "PROD.MDM.GOLDEN_COUNTERPARTY, PROD.MDM.CROSSWALK",
		Capability: map[string]string{"read": "planned", "write_back": "planned", "metadata": "planned (INFORMATION_SCHEMA, tags)", "lineage": "planned (ACCOUNT_USAGE.ACCESS_HISTORY)", "cdc": "planned (streams)"},
		Fields: []Field{
			{"account", "Account identifier", "myorg-myaccount", "Organisation-account form", false},
			{"user", "Service user", "FASTMDM_SVC", "", false},
			{"role", "Role", "FASTMDM_ROLE", "", false},
			{"warehouse", "Warehouse", "MDM_WH", "XS is enough for the demo volume", false},
			{"database", "Database", "PROD", "", false},
			{"private_key", "Private key (PKCS#8)", "", "Mounted as a secret file", true},
		},
		Steps: []string{
			"Create a role and a service user with RSA key-pair auth.",
			"Grant USAGE on the warehouse, database and schema, and SELECT on the source tables.",
			"For write-back, grant CREATE TABLE on PROD.MDM.",
			"Set the environment variables below and restart FastMDM.",
		},
		Snippets: []Snippet{
			{"Environment", "bash", "FASTMDM_SNOWFLAKE_ACCOUNT=myorg-myaccount\nFASTMDM_SNOWFLAKE_USER=FASTMDM_SVC\nFASTMDM_SNOWFLAKE_ROLE=FASTMDM_ROLE\nFASTMDM_SNOWFLAKE_WAREHOUSE=MDM_WH\nFASTMDM_SNOWFLAKE_DATABASE=PROD\nFASTMDM_SNOWFLAKE_PRIVATE_KEY_FILE=/run/secrets/snowflake_key.p8"},
			{"Setup", "sql", "CREATE ROLE FASTMDM_ROLE;\nCREATE USER FASTMDM_SVC DEFAULT_ROLE = FASTMDM_ROLE RSA_PUBLIC_KEY = 'MIIBIjANBgkqh...';\nGRANT USAGE ON WAREHOUSE MDM_WH TO ROLE FASTMDM_ROLE;\nGRANT USAGE ON DATABASE PROD TO ROLE FASTMDM_ROLE;\nGRANT USAGE ON SCHEMA PROD.KYC TO ROLE FASTMDM_ROLE;\nGRANT SELECT ON ALL TABLES IN SCHEMA PROD.KYC TO ROLE FASTMDM_ROLE;\nGRANT ROLE FASTMDM_ROLE TO USER FASTMDM_SVC;"},
			{"Publish golden records", "sql", "MERGE INTO PROD.MDM.GOLDEN_COUNTERPARTY t\nUSING @fastmdm_stage/golden.parquet s ON t.GOLDEN_ID = s.GOLDEN_ID\nWHEN MATCHED THEN UPDATE SET LEGAL_NAME = s.LEGAL_NAME, LEI = s.LEI, VERSION = s.VERSION\nWHEN NOT MATCHED THEN INSERT (GOLDEN_ID, LEGAL_NAME, LEI, VERSION) VALUES (s.GOLDEN_ID, s.LEGAL_NAME, s.LEI, s.VERSION);"},
		},
		DocsURL:     "https://docs.snowflake.com/en/developer-guide/golang/go-driver",
		DriverNotes: "Go driver: github.com/snowflakedb/gosnowflake",
	},
	{
		Key: "redshift", Name: "Amazon Redshift", Vendor: "AWS", Status: "stub",
		Summary:    "Read payment beneficiaries through the Redshift Data API with an IAM role, no long-lived passwords.",
		Auth:       "IAM role (Redshift Data API) or temporary credentials via GetClusterCredentials.",
		Reads:      "payments.public.beneficiaries",
		Writes:     "mdm.golden_counterparty via COPY from S3",
		Capability: map[string]string{"read": "planned", "write_back": "planned (COPY)", "metadata": "planned (SVV_TABLE_INFO)", "lineage": "not planned", "cdc": "not planned"},
		Fields: []Field{
			{"region", "AWS region", "eu-north-1", "", false},
			{"workgroup", "Serverless workgroup or cluster id", "payments-wg", "", false},
			{"database", "Database", "payments", "", false},
			{"role_arn", "IAM role ARN", "arn:aws:iam::123456789012:role/fastmdm-redshift", "Assumed by the app's task role", false},
			{"s3_stage", "S3 stage for write-back", "s3://bank-mdm-stage/fastmdm/", "", false},
		},
		Steps: []string{
			"Create an IAM role with redshift-data:ExecuteStatement and redshift-serverless:GetCredentials.",
			"Create a database user mapped to the role and grant SELECT on the beneficiary table.",
			"For write-back, allow the role to write to the S3 stage and COPY into mdm.golden_counterparty.",
			"Set the variables below and restart.",
		},
		Snippets: []Snippet{
			{"Environment", "bash", "FASTMDM_REDSHIFT_REGION=eu-north-1\nFASTMDM_REDSHIFT_WORKGROUP=payments-wg\nFASTMDM_REDSHIFT_DATABASE=payments\nFASTMDM_REDSHIFT_ROLE_ARN=arn:aws:iam::123456789012:role/fastmdm-redshift"},
			{"Grants", "sql", "CREATE USER \"IAMR:fastmdm-redshift\" PASSWORD DISABLE;\nGRANT USAGE ON SCHEMA public TO \"IAMR:fastmdm-redshift\";\nGRANT SELECT ON public.beneficiaries TO \"IAMR:fastmdm-redshift\";"},
		},
		DocsURL:     "https://docs.aws.amazon.com/redshift/latest/mgmt/data-api.html",
		DriverNotes: "Go SDK: github.com/aws/aws-sdk-go-v2/service/redshiftdata",
	},
	{
		Key: "azuresql", Name: "Azure SQL", Vendor: "Microsoft", Status: "stub",
		Summary:    "Read the markets counterparty book from Azure SQL Database or Managed Instance with Entra ID managed identity.",
		Auth:       "Microsoft Entra ID managed identity (recommended) or a contained database user.",
		Reads:      "markets.dbo.Counterparty",
		Writes:     "mdm.GoldenCounterparty",
		Capability: map[string]string{"read": "planned", "write_back": "planned", "metadata": "planned (sys.columns, sensitivity labels)", "lineage": "not planned", "cdc": "planned (change tracking)"},
		Fields: []Field{
			{"server", "Server", "bank-markets.database.windows.net", "", false},
			{"database", "Database", "markets", "", false},
			{"auth", "Authentication", "ActiveDirectoryManagedIdentity", "", false},
			{"client_id", "User-assigned identity client id", "00000000-0000-0000-0000-000000000000", "Optional", false},
		},
		Steps: []string{
			"Give the FastMDM container a managed identity.",
			"Create a contained user for the identity and add it to db_datareader.",
			"Enable change tracking on dbo.Counterparty for incremental loads.",
			"Set the variables below and restart.",
		},
		Snippets: []Snippet{
			{"Environment", "bash", "FASTMDM_AZURESQL_SERVER=bank-markets.database.windows.net\nFASTMDM_AZURESQL_DATABASE=markets\nFASTMDM_AZURESQL_AUTH=ActiveDirectoryManagedIdentity"},
			{"Grants", "sql", "CREATE USER [fastmdm-identity] FROM EXTERNAL PROVIDER;\nALTER ROLE db_datareader ADD MEMBER [fastmdm-identity];\nALTER TABLE dbo.Counterparty ENABLE CHANGE_TRACKING;"},
		},
		DocsURL:     "https://learn.microsoft.com/en-us/azure/azure-sql/database/connect-query-go",
		DriverNotes: "Go driver: github.com/microsoft/go-mssqldb (azuread)",
	},
	{
		Key: "bigquery", Name: "Google BigQuery", Vendor: "Google Cloud", Status: "stub",
		Summary:    "Use GLEIF LEI reference data in BigQuery to validate LEIs and Level 2 parents, and publish golden records to a dataset.",
		Auth:       "Workload identity federation or a service account with BigQuery Data Viewer and Job User.",
		Reads:      "ref-data.gleif.lei_records",
		Writes:     "bank-mdm.mdm.golden_counterparty",
		Capability: map[string]string{"read": "planned", "write_back": "planned", "metadata": "planned (INFORMATION_SCHEMA, Dataplex)", "lineage": "planned (Data Lineage API)", "cdc": "not planned"},
		Fields: []Field{
			{"project", "Project", "bank-mdm", "", false},
			{"dataset", "Dataset", "gleif", "", false},
			{"location", "Location", "EU", "", false},
			{"credentials", "Credentials JSON", "", "Prefer workload identity; mount a key only for a pilot", true},
		},
		Steps: []string{
			"Create a service account (or federate the container identity).",
			"Grant roles/bigquery.dataViewer on the reference dataset and roles/bigquery.jobUser on the project.",
			"For write-back, grant roles/bigquery.dataEditor on the mdm dataset.",
			"Set the variables below and restart.",
		},
		Snippets: []Snippet{
			{"Environment", "bash", "FASTMDM_BIGQUERY_PROJECT=bank-mdm\nFASTMDM_BIGQUERY_DATASET=gleif\nFASTMDM_BIGQUERY_LOCATION=EU\nGOOGLE_APPLICATION_CREDENTIALS=/run/secrets/bq.json   # pilot only"},
			{"LEI lookup", "sql", "SELECT lei, legal_name, ultimate_parent_lei\nFROM `ref-data.gleif.lei_records`\nWHERE lei IN UNNEST(@leis);"},
		},
		DocsURL:     "https://cloud.google.com/bigquery/docs/reference/libraries#client-libraries-install-go",
		DriverNotes: "Go client: cloud.google.com/go/bigquery",
	},
}

// All returns every integration in menu order.
func All() []Integration { return all }

// Get returns one integration by key.
func Get(key string) (Integration, bool) {
	for _, i := range all {
		if i.Key == key {
			return i, true
		}
	}
	return Integration{}, false
}

// TestConnection is the stub check shown on each page.
func TestConnection(key string) (ok bool, message string) {
	i, found := Get(key)
	if !found {
		return false, "Unknown integration."
	}
	return false, i.Name + " is a preview connector in FastMDM 0.2. The settings and grants on this page are the planned setup; no connection was attempted and nothing was stored."
}
