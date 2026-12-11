# The verbs of defs/sdk-ruby.yml, on the AWS SDK for Ruby.
require "bundler/inline"
require "erb"

gemfile do
  source "https://rubygems.org"
  gem "aws-sdk-s3", "1.245.2"
  # the SDK needs an XML parser and bundles none
  gem "rexml", "3.4.4"
end

env = ENV
bucket = env.fetch("BUCKET")
s3 = Aws::S3::Client.new(
  endpoint: env.fetch("ENDPOINT"),
  region: "us-east-1",
  force_path_style: true,
  access_key_id: env.fetch("ACCESS_KEY"),
  secret_access_key: env.fetch("SECRET_KEY"),
  ssl_ca_bundle: env.fetch("CA_FILE"),
)
# the transfer manager, so a large file goes up in parts
transfer = Aws::S3::TransferManager.new(client: s3)

verb, *args = ARGV
case verb
when "put"
  transfer.upload_file(args[0], bucket: bucket, key: args[1])
when "get"
  transfer.download_file(args[1], bucket: bucket, key: args[0])
when "list"
  s3.list_objects_v2(bucket: bucket, prefix: "#{args[0]}/").each do |page|
    page.contents.each { |object| puts object.key }
  end
when "delete"
  s3.delete_object(bucket: bucket, key: args[0])
when "copy"
  source = args[0].split("/", -1).map { |s| ERB::Util.url_encode(s) }.join("/")
  s3.copy_object(bucket: bucket, key: args[1], copy_source: "#{bucket}/#{source}")
when "presign"
  puts Aws::S3::Presigner.new(client: s3).presigned_url(:get_object, bucket: bucket, key: args[0], expires_in: 3600)
when "lifecycle"
  s3.get_bucket_lifecycle_configuration(bucket: bucket).rules.each do |rule|
    expire = rule.expiration&.days || "-"
    abort_days = rule.abort_incomplete_multipart_upload&.days_after_initiation || "-"
    puts "#{rule.id} prefix=#{rule.filter&.prefix} expire=#{expire} abort=#{abort_days}"
  end
when "replication"
  s3.get_bucket_replication(bucket: bucket).replication_configuration.rules.each do |rule|
    puts "#{rule.id} prefix=#{rule.filter&.prefix} status=#{rule.status} destination=#{rule.destination.bucket}"
  end
when "tags"
  s3.get_bucket_tagging(bucket: bucket).tag_set.each { |tag| puts "#{tag.key}=#{tag.value}" }
when "notification"
  s3.get_bucket_notification_configuration(bucket: bucket).topic_configurations.each do |topic|
    puts "#{topic.id} topic=#{topic.topic_arn} events=#{topic.events.join(',')}"
  end
when "logging"
  enabled = s3.get_bucket_logging(bucket: bucket).logging_enabled
  puts "target=#{enabled&.target_bucket} prefix=#{enabled&.target_prefix}"
when "put_tree"
  Dir.children(args[0]).sort.each do |name|
    transfer.upload_file(File.join(args[0], name), bucket: bucket, key: "#{args[1]}/#{name}")
  end
when "delete_tree"
  s3.list_objects_v2(bucket: bucket, prefix: "#{args[0]}/").each do |page|
    keys = page.contents.map { |object| { key: object.key } }
    next if keys.empty?
    errors = s3.delete_objects(bucket: bucket, delete: { objects: keys }).errors
    abort "not deleted: #{errors.inspect}" unless errors.empty?
  end
when "get_range"
  offset, length = args[1].to_i, args[2].to_i
  s3.get_object(bucket: bucket, key: args[0], range: "bytes=#{offset}-#{offset + length - 1}", response_target: args[3])
else
  abort "unknown verb #{verb}"
end
