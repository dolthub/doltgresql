// Copyright 2026 Dolthub, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package id

// This adds the system catalog tables to the cache, using the same OIDs as PostgreSQL. Clients such as pg_dump depend
// on these, as they identify catalog objects by the OID of the catalog table that they are stored in (for example,
// pg_namespace's tableoid must be 2615). Catalog views do not have fixed OIDs in PostgreSQL, so they are not included.
func init() {
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_default_acl"), 826)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_tablespace"), 1213)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_shdepend"), 1214)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_type"), 1247)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_attribute"), 1249)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_proc"), 1255)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_class"), 1259)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_authid"), 1260)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_auth_members"), 1261)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_database"), 1262)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_foreign_server"), 1417)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_user_mapping"), 1418)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_sequence"), 2224)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_foreign_data_wrapper"), 2328)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_shdescription"), 2396)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_aggregate"), 2600)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_am"), 2601)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_amop"), 2602)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_amproc"), 2603)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_attrdef"), 2604)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_cast"), 2605)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_constraint"), 2606)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_conversion"), 2607)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_depend"), 2608)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_description"), 2609)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_index"), 2610)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_inherits"), 2611)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_language"), 2612)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_largeobject"), 2613)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_namespace"), 2615)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_opclass"), 2616)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_operator"), 2617)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_rewrite"), 2618)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_statistic"), 2619)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_trigger"), 2620)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_opfamily"), 2753)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_db_role_setting"), 2964)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_largeobject_metadata"), 2995)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_extension"), 3079)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_foreign_table"), 3118)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_policy"), 3256)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_partitioned_table"), 3350)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_statistic_ext"), 3381)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_init_privs"), 3394)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_statistic_ext_data"), 3429)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_collation"), 3456)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_event_trigger"), 3466)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_enum"), 3501)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_range"), 3541)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_transform"), 3576)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_shseclabel"), 3592)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_seclabel"), 3596)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_ts_dict"), 3600)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_ts_parser"), 3601)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_ts_config"), 3602)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_ts_config_map"), 3603)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_ts_template"), 3764)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_replication_origin"), 6000)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_subscription"), 6100)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_subscription_rel"), 6102)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_publication"), 6104)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_publication_rel"), 6106)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_publication_namespace"), 6237)
	globalCache.setBuiltIn(NewId(Section_Table, "pg_catalog", "pg_parameter_acl"), 6243)
}
