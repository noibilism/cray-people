-- People: employees can ask to change their own bio data (non health fields) through the change request flow.
-- Blood group and genotype stay HR only and are deliberately not allowed here.

ALTER TABLE change_requests DROP CONSTRAINT change_requests_field_check;
ALTER TABLE change_requests ADD CONSTRAINT change_requests_field_check CHECK (field IN (
  'legal_name','date_of_birth','address','emergency_contact_name','emergency_contact_phone','emergency_contact_relationship','bank_account','phone',
  'gender','marital_status','nationality','state_of_origin','lga','alternate_phone','city','state','country_of_residence',
  'next_of_kin_name','next_of_kin_relationship','next_of_kin_phone','next_of_kin_address'));
