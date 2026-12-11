//JAVA 25
//DEPS software.amazon.awssdk:s3:2.59.9
//DEPS software.amazon.awssdk:s3-transfer-manager:2.59.9
//DEPS org.slf4j:slf4j-nop:1.7.36

// The verbs of defs/sdk-java.yml, on the AWS SDK for Java v2.
import java.io.FileInputStream;
import java.net.URI;
import java.nio.file.Files;
import java.nio.file.Path;
import java.security.KeyStore;
import java.security.cert.Certificate;
import java.security.cert.CertificateFactory;
import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import javax.net.ssl.TrustManagerFactory;
import software.amazon.awssdk.auth.credentials.AwsBasicCredentials;
import software.amazon.awssdk.auth.credentials.StaticCredentialsProvider;
import software.amazon.awssdk.core.async.AsyncResponseTransformer;
import software.amazon.awssdk.http.nio.netty.NettyNioAsyncHttpClient;
import software.amazon.awssdk.regions.Region;
import software.amazon.awssdk.services.s3.S3AsyncClient;
import software.amazon.awssdk.services.s3.S3Configuration;
import software.amazon.awssdk.services.s3.model.ObjectIdentifier;
import software.amazon.awssdk.services.s3.presigner.S3Presigner;
import software.amazon.awssdk.transfer.s3.S3TransferManager;

public class Client {
    public static void main(String[] args) throws Exception {
        var env = System.getenv();
        var bucket = env.get("BUCKET");
        var endpoint = URI.create(env.get("ENDPOINT"));
        var credentials = StaticCredentialsProvider.create(
            AwsBasicCredentials.create(env.get("ACCESS_KEY"), env.get("SECRET_KEY")));

        // the run's CA is its own, and the JVM reads no CA
        // bundle from the environment
        var trust = KeyStore.getInstance(KeyStore.getDefaultType());
        trust.load(null, null);
        try (var in = new FileInputStream(env.get("CA_FILE"))) {
            int i = 0;
            for (Certificate c : CertificateFactory.getInstance("X.509").generateCertificates(in)) {
                trust.setCertificateEntry("ca" + i++, c);
            }
        }
        var factory = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm());
        factory.init(trust);

        try (var http = NettyNioAsyncHttpClient.builder().tlsTrustManagersProvider(factory::getTrustManagers).build();
             // multipart, so the transfer manager sends a large file in parts
             var s3 = S3AsyncClient.builder()
                 .endpointOverride(endpoint).region(Region.US_EAST_1).forcePathStyle(true)
                 .credentialsProvider(credentials).httpClient(http).multipartEnabled(true).build();
             var transfer = S3TransferManager.builder().s3Client(s3).build()) {
            switch (args[0]) {
                case "put" -> upload(transfer, bucket, args[1], args[2]);
                case "get" -> {
                    Files.deleteIfExists(Path.of(args[2]));
                    transfer.downloadFile(d -> d.getObjectRequest(g -> g.bucket(bucket).key(args[1]))
                        .destination(Path.of(args[2]))).completionFuture().join();
                }
                case "list" -> s3.listObjectsV2Paginator(l -> l.bucket(bucket).prefix(args[1] + "/"))
                    .contents().subscribe(o -> System.out.println(o.key())).join();
                case "delete" -> s3.deleteObject(d -> d.bucket(bucket).key(args[1])).join();
                case "copy" -> s3.copyObject(c -> c.sourceBucket(bucket).sourceKey(args[1])
                    .destinationBucket(bucket).destinationKey(args[2])).join();
                case "presign" -> {
                    try (var presigner = S3Presigner.builder()
                            .endpointOverride(endpoint).region(Region.US_EAST_1).credentialsProvider(credentials)
                            .serviceConfiguration(S3Configuration.builder().pathStyleAccessEnabled(true).build())
                            .build()) {
                        System.out.println(presigner.presignGetObject(p -> p
                            .signatureDuration(Duration.ofHours(1))
                            .getObjectRequest(g -> g.bucket(bucket).key(args[1]))).url());
                    }
                }
                case "lifecycle" -> s3.getBucketLifecycleConfiguration(g -> g.bucket(bucket)).join().rules().forEach(rule -> {
                    var filter = rule.filter();
                    var expiration = rule.expiration();
                    var abort = rule.abortIncompleteMultipartUpload();
                    System.out.println(rule.id()
                        + " prefix=" + (filter == null || filter.prefix() == null ? "" : filter.prefix())
                        + " expire=" + (expiration == null || expiration.days() == null ? "-" : expiration.days())
                        + " abort=" + (abort == null ? "-" : abort.daysAfterInitiation()));
                });
                case "replication" -> s3.getBucketReplication(g -> g.bucket(bucket)).join()
                    .replicationConfiguration().rules().forEach(rule -> {
                        var filter = rule.filter();
                        System.out.println(rule.id()
                            + " prefix=" + (filter == null || filter.prefix() == null ? "" : filter.prefix())
                            + " status=" + rule.statusAsString()
                            + " destination=" + rule.destination().bucket());
                    });
                case "tags" -> s3.getBucketTagging(g -> g.bucket(bucket)).join().tagSet()
                    .forEach(tag -> System.out.println(tag.key() + "=" + tag.value()));
                case "notification" -> s3.getBucketNotificationConfiguration(g -> g.bucket(bucket)).join()
                    .topicConfigurations().forEach(topic -> System.out.println(topic.id()
                        + " topic=" + topic.topicArn() + " events=" + String.join(",", topic.eventsAsStrings())));
                case "logging" -> {
                    var enabled = s3.getBucketLogging(g -> g.bucket(bucket)).join().loggingEnabled();
                    System.out.println("target=" + (enabled == null ? "" : enabled.targetBucket())
                        + " prefix=" + (enabled == null ? "" : enabled.targetPrefix()));
                }
                case "put_tree" -> {
                    List<Path> files;
                    try (var entries = Files.list(Path.of(args[1]))) {
                        files = entries.sorted().toList();
                    }
                    for (Path file : files) {
                        upload(transfer, bucket, file.toString(), args[2] + "/" + file.getFileName());
                    }
                }
                case "delete_tree" -> {
                    var keys = new ArrayList<ObjectIdentifier>();
                    s3.listObjectsV2Paginator(l -> l.bucket(bucket).prefix(args[1] + "/"))
                        .contents().subscribe(o -> keys.add(ObjectIdentifier.builder().key(o.key()).build())).join();
                    // DeleteObjects takes 1000 keys
                    for (int i = 0; i < keys.size(); i += 1000) {
                        var batch = keys.subList(i, Math.min(i + 1000, keys.size()));
                        var errors = s3.deleteObjects(d -> d.bucket(bucket).delete(x -> x.objects(batch))).join().errors();
                        if (!errors.isEmpty()) {
                            throw new IllegalStateException("not deleted: " + errors);
                        }
                    }
                }
                case "get_range" -> {
                    long offset = Long.parseLong(args[2]);
                    long length = Long.parseLong(args[3]);
                    Files.deleteIfExists(Path.of(args[4]));
                    s3.getObject(g -> g.bucket(bucket).key(args[1]).range("bytes=" + offset + "-" + (offset + length - 1)),
                        AsyncResponseTransformer.toFile(Path.of(args[4]))).join();
                }
                default -> throw new IllegalArgumentException("unknown verb " + args[0]);
            }
        }
    }

    static void upload(S3TransferManager transfer, String bucket, String file, String key) {
        transfer.uploadFile(u -> u.source(Path.of(file)).putObjectRequest(p -> p.bucket(bucket).key(key)))
            .completionFuture().join();
    }
}
